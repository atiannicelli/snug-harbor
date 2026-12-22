package daemon

import (
	"context"

	"github.com/atiannicelli/snug-harbor/harbord/internal/ask"
	"github.com/atiannicelli/snug-harbor/harbord/internal/portalapi"
)

// askFinder gives Ask's search tool the stowed collections and files that the portal API already knows how to
// list. The portal server is built after Ask, so it's looked up when a search runs.
type askFinder struct{ d *Daemon }

var _ ask.Finder = askFinder{}

func (f askFinder) FindSources(ctx context.Context, q string, limit int) ([]ask.FindHit, error) {
	if f.d.portal == nil {
		return nil, nil
	}
	found, err := f.d.portal.FindSources(ctx, q, limit)
	return toFindHits(found), err
}

func (f askFinder) FindFiles(ctx context.Context, q string, limit int) ([]ask.FindHit, error) {
	if f.d.portal == nil {
		return nil, nil
	}
	found, err := f.d.portal.FindFiles(ctx, q, limit)
	return toFindHits(found), err
}

func toFindHits(found []portalapi.Found) []ask.FindHit {
	out := make([]ask.FindHit, 0, len(found))
	for _, f := range found {
		out = append(out, ask.FindHit{Kind: f.Kind, Title: f.Title, Summary: f.Summary, URL: f.URL, Section: f.Section})
	}
	return out
}
