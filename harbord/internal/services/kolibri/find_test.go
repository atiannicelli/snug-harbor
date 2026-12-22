package kolibri

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAndLinks(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != RootPath+"/api/content/contentnode_search/" {
			http.NotFound(w, r)
			return
		}
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total_results":3,"results":[
			{"id":"aaa","title":"Fractions of shapes","description":"Break shapes into equal parts.","kind":"topic",
			 "ancestors":[{"title":"Khan Academy"},{"title":"Math"},{"title":"Geometry"}]},
			{"id":"bbb","title":"Intro to fractions","description":"","kind":"video",
			 "ancestors":[{"title":"Khan Academy"},{"title":"Math"}]},
			{"id":"","title":"Broken","kind":"video"}]}`))
	}))
	defer srv.Close()
	s := &Service{base: srv.URL}

	got, err := s.Search(context.Background(), "  fractions & shapes ", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "search=fractions+%26+shapes") || !strings.Contains(gotQuery, "max_results=5") {
		t.Errorf("query sent to Kolibri: %q", gotQuery)
	}
	if len(got) != 2 {
		t.Fatalf("results: %+v", got)
	}
	if got[0].URL != "/learn/en/learn/#/topics/t/aaa" || got[0].Channel != "Khan Academy" ||
		strings.Join(got[0].Path, ">") != "Khan Academy>Math>Geometry" {
		t.Errorf("topic: %+v", got[0])
	}
	if got[1].URL != "/learn/en/learn/#/topics/c/bbb" {
		t.Errorf("a lesson opens at /topics/c/: %+v", got[1])
	}

	if got, err = s.Search(context.Background(), "   ", 5); err != nil || got != nil {
		t.Errorf("an empty query should do nothing: %v %v", got, err)
	}
}

func TestSearchErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	if _, err := (&Service{base: srv.URL}).Search(context.Background(), "x", 3); err == nil {
		t.Error("a Kolibri error must come back as an error, not as no results")
	}
}
