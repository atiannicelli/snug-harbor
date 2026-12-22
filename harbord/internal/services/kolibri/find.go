package kolibri

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/atiannicelli/snug-harbor/harbord/internal/ask"
	"github.com/atiannicelli/snug-harbor/harbord/internal/supervisor"
)

// searchClient has its own limit: Ask's tool call has a deadline of its own, and a stuck Kolibri shouldn't hold a
// connection past it.
var searchClient = &http.Client{Timeout: 15 * time.Second}

// Lesson is one search result: a video, exercise, document or topic in a channel.
type Lesson struct {
	ID          string
	Title       string
	Description string
	// Kind is video, exercise, document, audio, html5 or topic.
	Kind string
	// Channel is the title of the channel it is in, such as "Khan Academy (English - US curriculum)".
	Channel string
	// Path is the topics above it, from the channel down: "Math", "Early math", "Geometry".
	Path []string
	// URL opens it in Kolibri: a lesson page for a resource, and the topic page for a topic.
	URL string
}

// LessonURL is the Kolibri page for a content node. Resources open at /topics/c/ and topics at /topics/t/; the
// plain /topics/ route only knows channel roots, and sends any other id to the library home.
func LessonURL(id string, topic bool) string {
	route := "c"
	if topic {
		route = "t"
	}
	return RootPath + "/en/learn/#/topics/" + route + "/" + url.PathEscape(id)
}

// Search asks Kolibri's own content search, which covers every channel it has, in the order Kolibri ranks them.
func (s *Service) Search(ctx context.Context, query string, limit int) ([]Lesson, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit < 1 {
		limit = 5
	}
	u := s.base + RootPath + "/api/content/contentnode_search/?" +
		url.Values{"search": {query}, "max_results": {fmt.Sprint(limit)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := searchClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kolibri search: %s", resp.Status)
	}
	var body struct {
		Results []struct {
			ID          string `json:"id"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Kind        string `json:"kind"`
			Ancestors   []struct {
				Title string `json:"title"`
			} `json:"ancestors"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("kolibri search: %w", err)
	}
	var out []Lesson
	for _, r := range body.Results {
		if r.ID == "" || r.Title == "" {
			continue
		}
		l := Lesson{ID: r.ID, Title: r.Title, Description: r.Description, Kind: r.Kind,
			URL: LessonURL(r.ID, r.Kind == "topic")}
		for _, a := range r.Ancestors {
			l.Path = append(l.Path, a.Title)
		}
		if len(l.Path) > 0 {
			l.Channel = l.Path[0]
		}
		out = append(out, l)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// AskLearn adapts the service to ask.LearnSearcher, for Ask's search tool.
type AskLearn struct{ S *Service }

var _ ask.LearnSearcher = AskLearn{}

// Available reports whether Kolibri is up and has a channel to search.
func (a AskLearn) Available(context.Context) bool {
	a.S.mu.Lock()
	n := len(a.S.channels)
	a.S.mu.Unlock()
	st := a.S.proc.State()
	return n > 0 && (st == supervisor.Running || st == supervisor.Unhealthy)
}

// Search finds lessons and topics, with their path below the channel and a link.
func (a AskLearn) Search(ctx context.Context, query string, limit int) ([]ask.LearnHit, error) {
	ls, err := a.S.Search(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]ask.LearnHit, 0, len(ls))
	for _, l := range ls {
		// The channel is the first title in the path, which is already shown as the source.
		path := l.Path
		if len(path) > 0 {
			path = path[1:]
		}
		out = append(out, ask.LearnHit{Title: l.Title, Description: l.Description, Kind: l.Kind, Channel: l.Channel,
			Path: path, URL: l.URL})
	}
	return out, nil
}
