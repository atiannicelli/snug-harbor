package ask

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"
)

// searchPart is one place the search tool looks: its label (as the model reads it), what it found or why it failed.
type searchPart struct {
	label string
	// noun and nouns name what it finds, for the summary ("2 files").
	noun, nouns string
	run         func(ctx context.Context) (toolResult, error)

	res toolResult
	err error
}

// searchAll is the search tool: it looks everywhere something is stowed at once, so the model asks one question
// and gets back library articles, files, lessons, collections and the user's documents, each with a link. A place
// that fails or runs out of time doesn't spoil the others; the result says which one failed, because that is not
// the same as it having nothing.
func (s *Service) searchAll(ctx context.Context, sessionID string, args map[string]any) (toolResult, error) {
	q := argString(args, "query")
	if q == "" {
		return toolResult{}, errors.New("query is required")
	}
	// The model writes "knots for mountaineering book", and every part of the search does worse for the words that
	// aren't the subject: "book" pulls in pages with Book in their title, and "looking" matches nothing. Search for
	// the subject. Keep the model's own words when nothing is left of them.
	if k := keywords(q); k != "" {
		q = k
	}
	limit := argInt(args, "limit", 5, 1, 10)
	few := min(limit, 3)
	book := argString(args, "book")

	var parts []*searchPart
	if book != "" {
		// A book was named: search that book and nothing else.
		parts = append(parts, s.libraryPart(q, book, limit))
	} else if s.opts.Docs != nil && s.opts.Docs.HasDocuments(ctx, sessionID) {
		parts = append(parts, &searchPart{label: "your documents", noun: "passage", nouns: "passages",
			run: func(ctx context.Context) (toolResult, error) {
				return s.searchMyDocs(ctx, sessionID, map[string]any{"query": q, "limit": float64(few)})
			}})
	}
	if book == "" && s.opts.Library != nil && s.opts.Library.Available(ctx) {
		parts = append(parts, s.libraryPart(q, "", limit))
	}
	if book == "" && s.opts.Learn != nil && s.opts.Learn.Available(ctx) {
		parts = append(parts, &searchPart{label: "the courses", noun: "lesson", nouns: "lessons",
			run: func(ctx context.Context) (toolResult, error) { return s.searchLessons(ctx, q, few) }})
	}
	if book == "" && s.opts.Finder != nil {
		parts = append(parts,
			&searchPart{label: "the files", noun: "file", nouns: "files",
				run: func(ctx context.Context) (toolResult, error) { return s.searchFiles(ctx, q, few) }},
			&searchPart{label: "the list of collections", noun: "collection", nouns: "collections",
				run: func(ctx context.Context) (toolResult, error) { return s.searchCollections(ctx, q, few) }})
	}
	if len(parts) == 0 {
		return toolResult{}, errors.New("there is nothing to search")
	}

	// Each part gets most of the tool's time, so one slow part leaves the others a chance to answer.
	var wg sync.WaitGroup
	for _, p := range parts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, s.opts.ToolTimeout*3/5)
			defer cancel()
			p.res, p.err = p.run(pctx)
		}()
	}
	wg.Wait()

	var res toolResult
	var found, failed []string
	var firstErr error
	allTimedOut := true
	for _, p := range parts {
		if p.err != nil {
			s.log.Warn("search tool: part failed", "part", p.label, "err", p.err)
			failed = append(failed, p.label)
			if firstErr == nil {
				firstErr = p.err
			}
			if !errors.Is(p.err, context.DeadlineExceeded) {
				allTimedOut = false
			}
			continue
		}
		allTimedOut = false
		res.sources = append(res.sources, p.res.sources...)
		res.extra = append(res.extra, p.res.extra...)
		if n := len(p.res.sources); n > 0 {
			noun := p.nouns
			if n == 1 {
				noun = p.noun
			}
			found = append(found, fmt.Sprintf("%d %s", n, noun))
		}
	}
	if len(failed) == len(parts) {
		if allTimedOut {
			return toolResult{}, fmt.Errorf("search: %w", context.DeadlineExceeded)
		}
		return toolResult{}, fmt.Errorf("search failed: %w", firstErr)
	}
	res.count = len(res.sources)
	res.summary = "no results"
	if len(found) > 0 {
		res.summary = strings.Join(found, ", ")
	}
	if len(failed) > 0 {
		res.note = "Note: searching " + strings.Join(failed, " and ") + " failed, so those weren't checked. " +
			"This doesn't mean they have nothing. Say that part of the search failed and offer to try again."
	}
	return res, nil
}

func (s *Service) searchCollections(ctx context.Context, q string, limit int) (toolResult, error) {
	hits, err := s.opts.Finder.FindSources(ctx, q, limit)
	if err != nil {
		return toolResult{}, err
	}
	var res toolResult
	for _, h := range hits {
		c := Citation{Kind: "source", Title: h.Title, URL: h.URL, Snippet: strPtr(trimText(h.Summary, 300)),
			SourceTitle: strPtr("Collection in the " + h.Section + " section")}
		res.add(c, "A collection stowed on this computer. "+trimText(h.Summary, 300))
	}
	return res, nil
}

func (s *Service) searchFiles(ctx context.Context, q string, limit int) (toolResult, error) {
	hits, err := s.opts.Finder.FindFiles(ctx, q, limit)
	if err != nil {
		return toolResult{}, err
	}
	var res toolResult
	for _, h := range hits {
		c := Citation{Kind: "file", Title: h.Title, URL: h.URL, SourceTitle: strPtr(h.Summary)}
		res.add(c, "A file to open or download, from the collection "+h.Summary+".")
	}
	return res, nil
}

func (s *Service) searchLessons(ctx context.Context, q string, limit int) (toolResult, error) {
	hits, err := s.opts.Learn.Search(ctx, q, limit)
	if err != nil {
		return toolResult{}, err
	}
	var res toolResult
	for _, h := range hits {
		// Kolibri's search is loose: for "knots mountaineering" it returns picture books that mention mountains.
		// A lesson is only worth pointing at if its title, description or place in the course has the subject.
		if !mentions(q, h.Title, h.Description, strings.Join(h.Path, " ")) {
			continue
		}
		c := Citation{Kind: "lesson", Title: h.Title, URL: h.URL, Snippet: strPtr(trimText(h.Description, 300)),
			SourceTitle: strPtr(h.Channel)}
		where := h.Channel
		if len(h.Path) > 0 {
			where += " > " + strings.Join(h.Path, " > ")
		}
		kind := h.Kind
		if kind == "" {
			kind = "lesson"
		}
		extra := "A course " + kind + " in " + where + "."
		if h.Description != "" {
			extra += " " + trimText(h.Description, 300)
		}
		res.add(c, extra)
	}
	return res, nil
}

func (s *Service) libraryPart(q, book string, limit int) *searchPart {
	return &searchPart{label: "the library's articles", noun: "article", nouns: "articles",
		run: func(ctx context.Context) (toolResult, error) {
			return s.searchLibrary(ctx, map[string]any{"query": q, "book": book, "limit": float64(limit)})
		}}
}

// withSearch adds what a search for the person's own question finds to the list of books.
//
// A small model reads "do you have a biology textbook?" as a request for a list of books, and calls list_library,
// which holds only the library's own books, so the textbook (a file), a lesson or a map collection is never found
// and the model says there isn't one. Telling it so in the tool's description, in the rules or in the list itself
// didn't change what it did, so the answer to the question comes along with the list instead.
func (s *Service) withSearch(ctx context.Context, sessionID, question string, inventory toolResult) toolResult {
	q := keywords(question)
	if q == "" {
		return inventory
	}
	found, err := s.searchAll(ctx, sessionID, map[string]any{"query": q})
	if err != nil || len(found.sources) == 0 {
		return inventory
	}
	inventory.sources, inventory.extra, inventory.count = found.sources, found.extra, found.count
	inventory.note = found.note
	inventory.summary += ", " + found.summary
	inventory.text += "\n\nA search for what the user asked also found these, and they may answer the question:"
	return inventory
}

// fillerWords are the words of a question that don't help find anything. portalapi has a version of this that also
// folds plurals, for matching titles; here the words go to full-text search as they are.
var fillerWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a about all am an and any anything are as at be been but by can could did do does for from
		get got had has have how i if in into is it its me my of on or our please show some something tell than that the
		their them then there these they this to us was we were what when where which who why will with would you your
		look looking looked find finding found need needs want wants searching interested recommend suggest give
		article articles book books guide guides info information resource resources`) {
		m[w] = true
	}
	return m
}()

// keywords is a question without its filler: "Do you have a biology textbook?" becomes "biology textbook".
func keywords(q string) string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len(w) > 1 && !fillerWords[w] {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// mentions reports whether the texts have at least half of the keywords of a query, allowing a longer word to start
// with a short one ("mountain" is in "mountaineering") and a plural to match its singular.
func mentions(query string, texts ...string) bool {
	words := strings.Fields(keywords(query))
	if len(words) == 0 {
		return true
	}
	have := map[string]bool{}
	for _, t := range texts {
		for _, w := range strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			have[singular(w)] = true
		}
	}
	matched := 0
	for _, w := range words {
		w = singular(w)
		if have[w] {
			matched++
			continue
		}
		if len(w) >= 4 {
			for h := range have {
				if strings.HasPrefix(h, w) {
					matched++
					break
				}
			}
		}
	}
	return matched >= (len(words)+1)/2
}

func singular(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us"):
		return w[:len(w)-1]
	}
	return w
}
