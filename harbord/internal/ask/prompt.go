package ask

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"
)

// The admin can replace Ask's prompt with a file, with no rebuild and no restart. Options.PromptDir is a folder
// harbord owns and gives an ACL that lets admins edit in it:
//
//	prompt.md          the admin's prompt. When it exists and is valid, it replaces the built-in template
//	prompt.default.md  the built-in template, rewritten at every start, to copy from
//
// Deleting prompt.md goes back to the built-in prompt.
const (
	// PromptFile is the admin's prompt, inside Options.PromptDir.
	PromptFile = "prompt.md"
	// DefaultPromptFile is the current built-in prompt, rewritten at every start.
	DefaultPromptFile = "prompt.default.md"

	maxPromptBytes = 32 << 10
	placeholderRul = "{{rules}}"
	placeholderDay = "{{date}}"
)

// defaultTemplate is the built-in prompt. {{rules}} is where the library rules go and {{date}} is today's date.
const defaultTemplate = `You are the assistant in Snug Harbor, a private AI that runs on a computer in this home. It works with no internet, so you can't browse the web or know recent events. You are a general assistant: chat naturally, and help with writing, explaining, brainstorming, planning, maths, code and translation.

{{rules}}

For medical or emergency questions, give clear practical steps and say when to get professional help. Answer in the language of the question, in Markdown, and keep replies as short as the question deserves.

Today is {{date}}.
`

const defaultFileHeader = `<!--
This is Snug Harbor's built-in prompt for Ask. It is rewritten every time Snug Harbor starts, so don't edit it here.

To change how Ask behaves, copy this file to prompt.md in the same folder and edit the copy:

  cp prompt.default.md prompt.md

Ask reads prompt.md again on every message, so a saved change applies to the next message. Delete prompt.md to go back
to the built-in prompt.

Placeholders:
  {{rules}}  When to search the library, how to cite sources, and what to say when an answer is from memory. Snug
             Harbor writes it for each message. If your file leaves it out, the rules are added at the end, so the
             library and the "not looked up" disclosure keep working.
  {{date}}   Today's date.

Anything inside an HTML comment, like this note, isn't sent to the model. The file can be up to 32 KB.
The admin's "extra instructions" setting is still added after this prompt.
-->

`

var (
	reComment     = regexp.MustCompile(`(?s)<!--.*?-->`)
	reBlankRuns   = regexp.MustCompile(`\n{3,}`)
	rePlaceholder = regexp.MustCompile(`\{\{\s*[A-Za-z_]+\s*\}\}`)
)

// renderPrompt fills in a prompt template. Comments are dropped. The rules are always included: when the template
// has no {{rules}}, they follow it.
func renderPrompt(tmpl, rulesText string, now time.Time) string {
	t := reComment.ReplaceAllString(tmpl, "")
	if !strings.Contains(t, placeholderRul) {
		t = strings.TrimRight(t, "\n ") + "\n\n" + placeholderRul + "\n"
	}
	t = strings.NewReplacer(placeholderRul, rulesText, placeholderDay, now.Format("Monday 2 January 2006")).Replace(t)
	t = reBlankRuns.ReplaceAllString(t, "\n\n")
	return strings.TrimSpace(t) + "\n"
}

// promptCache remembers the prompt file for as long as its modification time and size stay the same.
type promptCache struct {
	valid   bool
	mod     time.Time
	size    int64
	tmpl    string
	present bool // the file was there and in use
}

// promptTemplate returns the template for the next answer: the admin's prompt file when there is a valid one,
// otherwise the built-in template. It looks at the file on every call, so edits apply to the next message. A file
// that is too big, empty or not UTF-8 is ignored with a warning, once for each change to it.
func (s *Service) promptTemplate() string {
	if s.opts.PromptDir == "" {
		return defaultTemplate
	}
	path := filepath.Join(s.opts.PromptDir, PromptFile)
	fi, err := os.Stat(path)

	s.promptMu.Lock()
	defer s.promptMu.Unlock()
	c := &s.prompt
	if err != nil {
		if c.present {
			s.log.Info("Ask prompt file removed; using the built-in prompt", "path", path)
		}
		*c = promptCache{}
		return defaultTemplate
	}
	if c.valid && c.mod.Equal(fi.ModTime()) && c.size == fi.Size() {
		return c.tmpl
	}
	*c = promptCache{valid: true, mod: fi.ModTime(), size: fi.Size(), tmpl: defaultTemplate}

	if !fi.Mode().IsRegular() {
		s.log.Warn("Ask prompt file isn't a regular file; using the built-in prompt", "path", path)
		return c.tmpl
	}
	if fi.Size() > maxPromptBytes {
		s.log.Warn("Ask prompt file is too big; using the built-in prompt", "path", path, "bytes", fi.Size(),
			"max_bytes", maxPromptBytes)
		return c.tmpl
	}
	b, err := os.ReadFile(path)
	if err != nil {
		// Most often the file is private to the admin: harbord runs as another user and needs to read it.
		s.log.Warn("can't read the Ask prompt file; using the built-in prompt (it must be readable by everyone)",
			"path", path, "err", err)
		return c.tmpl
	}
	text := string(b)
	switch {
	case !utf8.Valid(b):
		s.log.Warn("Ask prompt file isn't UTF-8 text; using the built-in prompt", "path", path)
		return c.tmpl
	case strings.TrimSpace(reComment.ReplaceAllString(text, "")) == "":
		s.log.Warn("Ask prompt file is empty; using the built-in prompt", "path", path)
		return c.tmpl
	}
	for _, p := range rePlaceholder.FindAllString(text, -1) {
		if p != placeholderRul && p != placeholderDay {
			s.log.Warn("Ask prompt file has a placeholder that isn't known and will be sent as written",
				"path", path, "placeholder", p)
		}
	}
	if !strings.Contains(reComment.ReplaceAllString(text, ""), placeholderRul) {
		s.log.Info("Ask prompt file has no {{rules}}; the library rules are added at the end", "path", path)
	}
	c.tmpl, c.present = text, true
	s.log.Info("using the Ask prompt file", "path", path, "bytes", len(b))
	return c.tmpl
}

// adminACL lets members of the admin group read, add, rename and delete files in the prompt folder from Finder.
const adminACL = "group:admin allow list,add_file,search,add_subdirectory,delete_child,readattr,writeattr," +
	"readextattr,writeextattr,readsecurity,file_inherit,directory_inherit"

// setupPromptDir creates the prompt folder, gives admins access to a folder it creates, and rewrites
// prompt.default.md. The admin's prompt.md is never touched.
func (s *Service) setupPromptDir(ctx context.Context) error {
	dir := s.opts.PromptDir
	if dir == "" {
		return nil
	}
	_, statErr := os.Stat(dir)
	created := os.IsNotExist(statErr)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if created && runtime.GOOS == "darwin" {
		if out, err := exec.CommandContext(ctx, "/bin/chmod", "+a", adminACL, dir).CombinedOutput(); err != nil {
			// The prompt still works; the admin needs sudo to put prompt.md here.
			s.log.Warn("couldn't let admins edit the Ask prompt folder", "dir", dir, "err", err,
				"output", strings.TrimSpace(string(out)))
		}
	}
	return writeFileAtomic(filepath.Join(dir, DefaultPromptFile), []byte(defaultFileHeader+defaultTemplate), 0o644)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return fmt.Errorf("chmod: %w", err)
	}
	return os.Rename(name, path)
}
