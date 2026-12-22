package portalapi

import (
	"context"
	"strings"
	"testing"

	"github.com/atiannicelli/snug-harbor/harbord/internal/model"
)

func titles(fs []Found) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Title)
	}
	return strings.Join(out, " | ")
}

func TestFindSources(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()

	// The file collections link to their own page, and plurals fold.
	got, err := f.srv.FindSources(ctx, "do you have any textbooks", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].Kind != "source" || got[0].Section != "files" || got[0].URL != "/#/files?stores="+f.files.ID {
		t.Fatalf("textbooks: %+v", got)
	}

	// The category's own words count: the education collections are found by what education covers.
	if got, _ = f.srv.FindSources(ctx, "courses and lessons", 5); len(got) == 0 || got[0].Section != "files" {
		t.Errorf("a category description should be searchable: %+v", got)
	}

	// The library's books are found through the library's own search, which also matches their titles, so they
	// aren't offered here a second time. A collection on a drive that isn't there and a language model never are.
	for _, q := range []string{"appropedia", "map region rhode island", "overture", "gemma vision model"} {
		got, _ = f.srv.FindSources(ctx, q, 5)
		for _, h := range got {
			low := strings.ToLower(h.Title)
			if strings.Contains(low, "appropedia") || strings.Contains(low, "overture") || strings.Contains(low, "gemma") {
				t.Errorf("%q offered %q", q, h.Title)
			}
		}
	}

	// A question made only of filler words finds nothing, and limit is honoured.
	if got, _ = f.srv.FindSources(ctx, "do you have any articles on", 5); len(got) != 0 {
		t.Errorf("filler matched: %+v", got)
	}
	if got, _ = f.srv.FindSources(ctx, "textbooks courses lessons education", 1); len(got) > 1 {
		t.Errorf("limit ignored: %d", len(got))
	}
}

func TestFindFiles(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()

	got, err := f.srv.FindFiles(ctx, "do you have a biology textbook", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].Title != "Biology 2e" || got[0].Kind != "file" ||
		got[0].URL != "/files/"+f.files.ID+"/biology-2e.pdf" || got[0].Summary != f.files.Title {
		t.Fatalf("biology: %+v", got)
	}

	got, _ = f.srv.FindFiles(ctx, "chemistry", 5)
	if len(got) != 1 || got[0].URL != "/files/"+f.files.ID+"/sub/chemistry-2e.pdf" {
		t.Errorf("a file in a folder: %+v", got)
	}

	// The title comes from the file name when the adapter recorded none, and plurals fold.
	if got, _ = f.srv.FindFiles(ctx, "physics textbooks", 5); len(got) == 0 || got[0].Title != "College physics 2e" {
		t.Errorf("physics: %s", titles(got))
	}
	if got, _ = f.srv.FindFiles(ctx, "underwater basket weaving", 5); len(got) != 0 {
		t.Errorf("nothing should match: %+v", got)
	}
}

func TestFindFilesSkipsOfflineCollections(t *testing.T) {
	f := newFixture(t, func(d *Deps) {
		inner := d.Stores
		d.Stores = func(ctx context.Context) ([]model.StoreEntry, error) {
			es, err := inner(ctx)
			for i := range es {
				if es[i].SupplyID == "openstax-textbooks" {
					es[i].State = model.StoreOffline
				}
			}
			return es, err
		}
	})
	if got, _ := f.srv.FindFiles(context.Background(), "biology", 5); len(got) != 0 {
		t.Errorf("an offline drive's files must not be offered: %+v", got)
	}
}

func TestQueryWords(t *testing.T) {
	cases := map[string]string{
		"do you have any articles on knots and mountaineering": "knot mountaineering",
		"How do I tie a bowline knot?":                         "tie bowline knot",
		"batteries":                                            "battery",
		"glass":                                                "glass",
		"the and of":                                           "",
	}
	for in, want := range cases {
		if got := strings.Join(queryWords(in), " "); got != want {
			t.Errorf("queryWords(%q) = %q, want %q", in, got, want)
		}
	}
	if !wordIn(wordSet("Mountaineering knots"), "mountain") || wordIn(wordSet("Mountaineering"), "mount") == false {
		t.Error("a word should find a longer one that starts with it")
	}
	if wordIn(wordSet("Mountaineering"), "man") {
		t.Error("short words must match whole words only")
	}
}
