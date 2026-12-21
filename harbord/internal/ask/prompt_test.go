package ask

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// promptFixture is a fixture whose prompt folder is a temporary directory, with one conversation open.
type promptFixture struct {
	*fixture
	dir, sid string
	tick     int
}

func newPromptFixture(t *testing.T) *promptFixture {
	t.Helper()
	dir := t.TempDir()
	f := newFixture(t, func(o *Options) { o.PromptDir = dir })
	return &promptFixture{fixture: f, dir: dir, sid: f.newSession(t, "client-a")}
}

// write replaces prompt.md and gives it a new modification time, so the change is seen however fast the test runs.
func (p *promptFixture) write(t *testing.T, content string) {
	t.Helper()
	path := filepath.Join(p.dir, PromptFile)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	p.tick++
	mod := time.Now().Add(time.Duration(p.tick) * time.Minute)
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

// systemPrompt sends a message and returns the system prompt the model got for it.
func (p *promptFixture) systemPrompt(t *testing.T) string {
	t.Helper()
	p.ol.push(reply{content: []string{"ok"}})
	p.ask(t, p.sid, "client-a", `{"content":"hello"}`)
	reqs := p.ol.requests()
	return reqs[len(reqs)-1].Messages[0].Content
}

const builtinPersona = "You are the assistant in Snug Harbor"

func TestPromptDefaultAndReferenceFile(t *testing.T) {
	p := newPromptFixture(t)

	got := p.systemPrompt(t)
	if !strings.Contains(got, builtinPersona) || !strings.Contains(got, "Searching is best") ||
		!strings.Contains(got, "Today is ") || strings.Contains(got, "{{") {
		t.Errorf("built-in prompt: %q", got)
	}

	// The reference file is there to copy from, and rendering it gives the built-in prompt.
	path := filepath.Join(p.dir, DefaultPromptFile)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "cp prompt.default.md prompt.md") || !strings.Contains(string(b), "{{rules}}") {
		t.Errorf("reference file: %q", b)
	}
	now := time.Now()
	r := rules(modeAuto, nil)
	if renderPrompt(string(b), r, now) != renderPrompt(defaultTemplate, r, now) {
		t.Error("the reference file doesn't render to the built-in prompt")
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
		t.Errorf("reference file mode %v", fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(p.dir, PromptFile)); !os.IsNotExist(err) {
		t.Errorf("Snug Harbor must never create prompt.md itself: %v", err)
	}
}

func TestPromptFileEditsApplyWithoutRestart(t *testing.T) {
	p := newPromptFixture(t)
	p.write(t, "You are Captain Salt, a gruff sea captain.\n\n{{rules}}\n\n<!-- note to self -->\nToday is {{date}}.\n")

	got := p.systemPrompt(t)
	if !strings.Contains(got, "You are Captain Salt") || strings.Contains(got, builtinPersona) {
		t.Errorf("the file should replace the built-in prompt: %q", got)
	}
	if !strings.Contains(got, "Searching is best") || strings.Contains(got, "{{") {
		t.Errorf("rules and date should be filled in: %q", got)
	}
	if strings.Contains(got, "note to self") || strings.Contains(got, "<!--") {
		t.Errorf("comments should be dropped: %q", got)
	}

	p.write(t, "You are Pip, a cheerful ship's cat.\n{{rules}}\n")
	if got := p.systemPrompt(t); !strings.Contains(got, "Pip") || strings.Contains(got, "Captain Salt") {
		t.Errorf("an edit should apply to the next message: %q", got)
	}

	if err := os.Remove(filepath.Join(p.dir, PromptFile)); err != nil {
		t.Fatal(err)
	}
	if got := p.systemPrompt(t); !strings.Contains(got, builtinPersona) || strings.Contains(got, "Pip") {
		t.Errorf("deleting the file should restore the built-in prompt: %q", got)
	}
}

func TestPromptFileCannotDropTheRules(t *testing.T) {
	p := newPromptFixture(t)
	p.write(t, "Be terse.")

	got := p.systemPrompt(t)
	i, j := strings.Index(got, "Be terse."), strings.Index(got, "Searching is best")
	if i < 0 || j < 0 || j < i {
		t.Errorf("the rules should follow a file that leaves out {{rules}}: %q", got)
	}

	// With the library off, the file still can't turn off the "not looked up" disclosure.
	p.ol.push(reply{content: []string{"ok"}})
	p.ask(t, p.sid, "client-a", `{"content":"hello","mode":"off"}`)
	reqs := p.ol.requests()
	if off := reqs[len(reqs)-1].Messages[0].Content; !strings.Contains(off, "haven't checked it against the library") {
		t.Errorf("off-mode disclosure missing: %q", off)
	}
}

func TestPromptFileKeepsExtraInstructions(t *testing.T) {
	p := newPromptFixture(t)
	p.patch(t, `{"extra_instructions":"Our emergency number is 555-0100."}`)
	p.write(t, "You are Captain Salt.\n{{rules}}\n")

	got := p.systemPrompt(t)
	if !strings.Contains(got, "Captain Salt") || !strings.HasSuffix(strings.TrimSpace(got), "Our emergency number is 555-0100.") {
		t.Errorf("extra instructions should still come last: %q", got)
	}
}

func TestPromptFileProblemsFallBack(t *testing.T) {
	p := newPromptFixture(t)
	for name, content := range map[string]string{
		"empty":         "  \n",
		"only comments": "<!-- nothing here -->\n",
		"too big":       strings.Repeat("a", maxPromptBytes+1),
		"not utf-8":     "You are \xff\xfe a pirate.",
	} {
		p.write(t, content)
		if got := p.systemPrompt(t); !strings.Contains(got, builtinPersona) {
			t.Errorf("%s: the built-in prompt should be used, got %q", name, got[:min(len(got), 80)])
		}
	}

	// A directory called prompt.md is no use either.
	if err := os.Remove(filepath.Join(p.dir, PromptFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(p.dir, PromptFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := p.systemPrompt(t); !strings.Contains(got, builtinPersona) {
		t.Errorf("directory: %q", got)
	}
}

func TestNoPromptDirUsesBuiltIn(t *testing.T) {
	f := newFixture(t, nil)
	sid := f.newSession(t, "client-a")
	f.ol.push(reply{content: []string{"ok"}})
	f.ask(t, sid, "client-a", `{"content":"hello"}`)
	if got := f.ol.requests()[0].Messages[0].Content; !strings.Contains(got, builtinPersona) {
		t.Errorf("prompt: %q", got)
	}
}
