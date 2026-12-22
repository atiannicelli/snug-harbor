package portalapi

import (
	"context"
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/atiannicelli/snug-harbor/harbord/internal/manifest"
	"github.com/atiannicelli/snug-harbor/harbord/internal/model"
)

// Found is something stowed on this Mac that Ask can point a person at: a collection, or a file in one.
type Found struct {
	// Kind is "source" for a stowed collection and "file" for one file in a collection.
	Kind  string
	Title string
	// Summary is what the collection is, or for a file the collection it is in.
	Summary string
	// URL is a portal link: a route ("/#/...") for a collection, the file's own URL for a file.
	URL string
	// Section is the portal section that holds it, such as "library" or "files".
	Section string
}

// findable reports whether a collection is worth pointing at, and the portal section it is in. Language models
// aren't something to read, nobody should be sent to the photo library by a search, and the library's books are
// found through the library's own search, which also matches their titles.
func findable(it *manifest.Supply) (string, bool) {
	sec := it.Serve.Section
	switch sec {
	case "", "none", "ask", "photos":
		return "", false
	case "library":
		// Books are searched, and listed by title, through the library itself.
		return "", false
	}
	return sec, true
}

// fallbackRoute is where a collection opens when its entry has no portal path of its own.
func fallbackRoute(sec string, e *model.StoreEntry) string {
	switch sec {
	case "files":
		return "/#/files?stores=" + e.ID
	case "library", "learn", "maps", "media", "apps", "tools":
		return "/#/" + sec
	}
	return ""
}

// FindSources looks for stowed collections that match a question, by their title, summary, tags and category, so Ask
// can answer "what do you have on X?" at the level of collections and link to them.
func (s *Server) FindSources(ctx context.Context, q string, limit int) ([]Found, error) {
	all, err := s.served(ctx)
	if err != nil {
		return nil, err
	}
	words := queryWords(q)
	if len(words) == 0 {
		return nil, nil
	}
	type scored struct {
		f     Found
		score float64
	}
	var hits []scored
	for _, sv := range all {
		e, it := sv.entry, sv.item
		sec, ok := findable(it)
		if !ok || e.State == model.StoreOffline {
			continue
		}
		score, matched := scoreFields(words, []field{
			{it.Title + " " + e.Title, 4},
			{strings.Join(it.Tags, " "), 3},
			{categoryText(it.Category), 2},
			{it.Summary + " " + it.Description, 1.5},
			{it.Publisher, 1},
		})
		if matched < need(len(words)) {
			continue
		}
		url := ""
		if e.PortalPath != nil {
			url = *e.PortalPath
		}
		if url == "" {
			url = fallbackRoute(sec, e)
		}
		if url == "" {
			continue
		}
		hits = append(hits, scored{Found{Kind: "source", Title: e.Title, Summary: it.Summary, URL: url, Section: sec}, score})
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return hits[a].f.Title < hits[b].f.Title
	})
	out := make([]Found, 0, min(limit, len(hits)))
	for i := 0; i < len(hits) && i < limit; i++ {
		out = append(out, hits[i].f)
	}
	return out, nil
}

// FindFiles looks for files in the file collections (textbooks, manuals, firmware, databases) by their title and
// file name, with the collection's title and tags counting too. It doesn't open the files.
func (s *Server) FindFiles(ctx context.Context, q string, limit int) ([]Found, error) {
	all, err := s.served(ctx)
	if err != nil {
		return nil, err
	}
	words := queryWords(q)
	if len(words) == 0 {
		return nil, nil
	}
	type scored struct {
		f     Found
		score float64
	}
	var hits []scored
	for _, sv := range all {
		e, it := sv.entry, sv.item
		if it.Serve.Service != "files" || e.State == model.StoreOffline {
			continue
		}
		collection := e.Title + " " + strings.Join(it.Tags, " ")
		for _, name := range e.Internal.Files {
			if isSourceFile(it, name) {
				continue
			}
			base := path.Base(name)
			title := e.Internal.Meta[MetaFileTitle+name]
			if title == "" {
				title = titleFromFilename(base)
			}
			score, matched := scoreFields(words, []field{{title + " " + base, 4}, {collection, 1.5}})
			if matched < need(len(words)) {
				continue
			}
			hits = append(hits, scored{Found{Kind: "file", Title: title, Summary: e.Title,
				URL: "/files/" + e.ID + "/" + escapePath(name), Section: "files"}, score})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return hits[a].f.Title < hits[b].f.Title
	})
	out := make([]Found, 0, min(limit, len(hits)))
	for i := 0; i < len(hits) && i < limit; i++ {
		out = append(out, hits[i].f)
	}
	return out, nil
}

// categoryText is a category's name and what it covers, so "outdoor skills" finds the survival collections.
func categoryText(id string) string {
	for _, c := range manifest.Categories {
		if c.ID == id {
			return c.ID + " " + c.Title + " " + c.Description
		}
	}
	return id
}

// need is how many of a question's words a result must match. A long question has filler in it, so it needs only
// half of them.
func need(words int) int { return (words + 1) / 2 }

type field struct {
	text   string
	weight float64
}

// scoreFields adds up the weight of every field each query word appears in, and counts the query words that
// appeared anywhere.
func scoreFields(words []string, fields []field) (score float64, matched int) {
	sets := make([]map[string]bool, len(fields))
	for i, f := range fields {
		sets[i] = wordSet(f.text)
	}
	for _, w := range words {
		hit := false
		for i, f := range fields {
			if wordIn(sets[i], w) {
				score += f.weight
				hit = true
			}
		}
		if hit {
			matched++
		}
	}
	return score, matched
}

// wordIn reports whether w is one of the words, or the start of a longer one ("mountain" finds "mountaineering").
func wordIn(set map[string]bool, w string) bool {
	if set[w] {
		return true
	}
	if len(w) < 4 {
		return false
	}
	for word := range set {
		if strings.HasPrefix(word, w) {
			return true
		}
	}
	return false
}

var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a about all am an and any are as at be been but by can could did do does for from
		get got had has have how i if in into is it its me my of on or our please show some tell than that the their
		them then there these they this to us was we were what when where which who why will with would you your
		article articles book books file files guide guides info information resource resources`) {
		m[w] = true
	}
	return m
}()

// queryWords is the words of a question that carry meaning: lower case, without filler, plurals folded.
func queryWords(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range splitWords(q) {
		if len(w) < 2 || stopWords[w] {
			continue
		}
		w = stem(w)
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

func wordSet(text string) map[string]bool {
	m := map[string]bool{}
	for _, w := range splitWords(text) {
		m[stem(w)] = true
	}
	return m
}

func splitWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// stem folds the plural away, so "knots" finds "knot" and "batteries" finds "battery".
func stem(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us"):
		return w[:len(w)-1]
	}
	return w
}
