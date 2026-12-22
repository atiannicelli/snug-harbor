package kiwix

import (
	"context"

	"github.com/atiannicelli/snug-harbor/harbord/internal/ask"
	"github.com/atiannicelli/snug-harbor/harbord/internal/supervisor"
)

// AskLibrary adapts the service to ask.LibrarySearcher for Ask's search_library, list_library and read_article
// tools.
type AskLibrary struct{ S *Service }

var _ ask.LibrarySearcher = AskLibrary{}

// Available reports whether a book is served and kiwix-serve is up.
func (a AskLibrary) Available(ctx context.Context) bool {
	if _, err := a.S.visible(ctx); err != nil {
		return false
	}
	st := a.S.proc.State()
	return st == supervisor.Running || st == supervisor.Unhealthy || st == supervisor.Starting
}

// Search runs a full-text search in book, or across the books of the most relevant language when book is "".
// Books without a full-text index come back as title matches (Match "title", possibly with no article path).
func (a AskLibrary) Search(ctx context.Context, query, book string, limit int) ([]ask.LibraryHit, error) {
	q := SearchQuery{Q: query, Limit: limit}
	if book != "" {
		q.Books = []string{book}
	}
	res, err := a.S.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]ask.LibraryHit, 0, len(res.Results))
	for _, h := range res.Results {
		_, path, ok := ParseContentURL(h.URL)
		if !ok && h.Match != "title" {
			continue
		}
		out = append(out, ask.LibraryHit{BookID: h.BookID, BookTitle: h.BookTitle, Path: path, Title: h.Title,
			Snippet: h.Snippet, URL: h.URL, Match: h.Match})
	}
	return out, nil
}

// Books lists every served book, in every language, for Ask's list_library inventory.
func (a AskLibrary) Books(ctx context.Context) ([]ask.LibraryBook, error) {
	books, _, err := a.S.Books(ctx, "", "", "")
	if err != nil {
		return nil, err
	}
	out := make([]ask.LibraryBook, 0, len(books))
	for _, b := range books {
		out = append(out, ask.LibraryBook{ID: b.ID, Title: b.Title, Description: b.Description,
			Language: b.Language, Category: b.Category,
			// A book of a page or two has an index with nothing in it: say so, or the model tells people the
			// book's contents were searched.
			FullTextSearch: b.FullTextSearch && (b.ArticleCount == 0 || b.ArticleCount > thinBookArticles)})
	}
	return out, nil
}

// Article returns one page as plain text.
func (a AskLibrary) Article(ctx context.Context, book, path string) (ask.Article, error) {
	title, text, err := a.S.ArticleText(ctx, book, path)
	if err != nil {
		return ask.Article{}, err
	}
	out := ask.Article{BookID: book, Path: path, Title: title, Text: text,
		URL: RootPath + "/content/" + book + "/" + escapePath(path)}
	a.S.mu.Lock()
	if b, ok := a.S.byID[book]; ok && b.info != nil {
		out.BookTitle = b.info.Title
	}
	a.S.mu.Unlock()
	if out.BookTitle == "" {
		out.BookTitle = book
	}
	return out, nil
}
