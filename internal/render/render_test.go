package render

import (
	"iter"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/refs"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func note1(t testing.TB, name, text string) *refs.File {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := refs.Read(dashboard.RefSource{Name: "notes", Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	return s.Files[0]
}

var links = Links{
	Note: func(p string) string {
		if p == "git/undo.md" {
			return "/refs/notes/git/undo.md"
		}
		return ""
	},
	Image: func(p string) string {
		if strings.HasSuffix(p, ".png") {
			return "/refs/notes/raw/" + p
		}
		return ""
	},
	Other: func(p string) string { return "https://git.example.com/edit/" + p },
}

func page(t testing.TB, text string) string {
	t.Helper()
	p, err := Note(note1(t, "git/a.md", text), links)
	if err != nil {
		t.Fatal(err)
	}
	return string(p.HTML)
}

func has(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("no %s in\n%s", w, body)
		}
	}
}

func hasNot(t *testing.T, body string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(body, w) {
			t.Errorf("found %s in\n%s", w, body)
		}
	}
}

// N.1: a note can't run anything.
func TestHostileNote(t *testing.T) {
	body := page(t, "<script>alert(1)</script>\n\n<img src=x.png onerror=alert(1) width=40>\n\n[x](javascript:alert(1)) [y](data:text/html,1)\n\n"+
		"<div style=\"background:url(//evil)\" onclick=alert(1) class=\"panel\" id=\"palette\">z</div>\n\n<iframe src=//evil></iframe>\n\n<a href=\"java&#10;script:alert(1)\">q</a>\n\n# <b id=palette>h</b>\n\n<svg onload=alert(1)>\n")
	hasNot(t, body, "<script", " onerror", "javascript:", "data:text", " onclick", "style=", `id="palette"`, "<iframe", "<svg", `class="panel"`, "script:")
	has(t, body, "&lt;script&gt;alert(1)&lt;/script&gt;", `<img src="/refs/notes/raw/git/x.png" loading="lazy" alt="" width="40"/>`)
}

// The code blocks are put in after the allow-list, so a note must not be able to have one land inside an attribute.
func TestMarksStayInText(t *testing.T) {
	body := page(t, "<img src=x.png alt=\"\n\n```\n onerror=alert(1) \n```\n\n\">\n\n<img alt=\"`a`\" src=x.png>\n\n![ `b` onerror=alert(1) ](x.png)\n")
	hasNot(t, body, `alt="<`, `alt="bn`)
	for _, p := range strings.Split(body, "<img")[1:] {
		if tag, _, _ := strings.Cut(p, ">"); strings.Contains(tag, "<") || strings.Contains(tag, "data-copy") {
			t.Errorf("an image tag holds something else: %s", tag)
		}
	}
}

// What a note leaves open is closed, so it can't take the page's own markup with it.
func TestOpenTags(t *testing.T) {
	body := page(t, "</div></div></article>\n\n<div align=center>\n\nhello\n\nuse <title> and <name> here\n\nend\n")
	if strings.Count(body, "<div") != strings.Count(body, "</div>") {
		t.Errorf("unbalanced: %s", body)
	}
	has(t, body, `class="md-center"`, "&lt;title&gt; and &lt;name&gt; here", "end")
}

// UAT 3.4
func TestCopy(t *testing.T) {
	for in, want := range map[string]string{
		"git push   # the first":        "git push",
		"  cd -":                        "cd -",
		"# only a comment":              "",
		"":                              "",
		`echo "a # b" # c`:              `echo "a # b"`,
		`grep '#  x' f`:                 `grep '#  x' f`,
		"curl https://x.example.com/#a": "curl https://x.example.com/#a",
		"echo ${#name} # length":        "echo ${#name}",
		"$ ls":                          "ls",
	} {
		if got := commands([]string{in})[0]; got != want {
			t.Errorf("%q copies %q, want %q", in, got, want)
		}
	}
	got := commands(strings.Split("helm upgrade x \\\n  --install\ncat <<'EOF' > f\n# kept\na\nEOF\nls", "\n"))
	want := []string{"helm upgrade x \\\n  --install", "", "cat <<'EOF' > f\n# kept\na\nEOF", "", "", "", "ls"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d copies %q, want %q", i+1, got[i], want[i])
		}
	}
	body := page(t, "- run `git gc` now and then\n- `a` or `b`\n\n```yaml\na: 1\nb: 2\n```\n")
	has(t, body, `<code>git gc</code><button type="button" class="cp-in" data-copy="git gc"`, "data-copy=\"a: 1\nb: 2\"")
	hasNot(t, body, `data-copy="a"`)
}

func TestCopyOneLine(t *testing.T) {
	f := note1(t, "a.md", "run `git gc` now\n`a` or `b`\n```bash\n# x\nhelm a \\\n  --b\nls  # c\n```\n```yaml\n  k: v # w\n```\n")
	for line, want := range map[int]string{1: "git gc", 2: "`a` or `b`", 5: "helm a \\\n  --b", 6: "helm a \\\n  --b", 7: "ls", 10: "k: v # w", 0: "", 99: ""} {
		if got := Copy(f, line); got != want {
			t.Errorf("line %d copies %q, want %q", line, got, want)
		}
	}
}

func TestLinesHeadingsAndLinks(t *testing.T) {
	p, err := Note(note1(t, "git/a.md", "# Git\n\n## Undo & redo\n```bash\n# last\ngit reset <ref>\n```\n- one\n- two\n\n## Undo & redo\n[a](undo.md#the-last-one) [b](../git/undo.md) [c](run.sh) [d](#undo--redo) [e](https://x.example.com) [f](../../etc/passwd)\n\n![far](https://img.example.com/a.png)\n\n| a | b |\n|---|:-:|\n| 1 | 2 |\n"), links)
	if err != nil {
		t.Fatal(err)
	}
	body := string(p.HTML)
	has(t, body, `<h2 id="h-undo--redo"><span id="L3"></span>`, `id="L6"><span class="tx">git reset &lt;ref&gt;`, `<li id="L8">`, `<li id="L9">`, `id="h-undo--redo-1"`,
		`href="/refs/notes/git/undo.md#h-the-last-one"`, `href="/refs/notes/git/undo.md"`, `href="https://git.example.com/edit/git/run.sh"`,
		`href="#h-undo--redo"`, `<a class="md-missing" href="https://img.example.com/a.png">Picture: far</a>`, `<div class="md-table"`, `class="md-center"`, `<span class="c-c"># last</span>`)
	hasNot(t, body, "<h1", "passwd\"")
	if len(p.TOC) != 2 || p.TOC[0].Text != "Undo & redo" {
		t.Errorf("contents: %+v", p.TOC)
	}
	for _, id := range []string{"L3", "L6", "L8", "h-undo--redo"} {
		if n := strings.Count(body, `id="`+id+`"`); n != 1 {
			t.Errorf("%d elements have the id %s", n, id)
		}
	}
}

func FuzzNote(f *testing.F) {
	f.Add("<div>\n\n```\nx\n```\n</p><table><td>`a`")
	f.Add("- [ ] a\n  > # b\n<img src='a.png' alt='`x`'>")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			return
		}
		body := page(t, s)
		low := strings.ToLower(body)
		for _, bad := range []string{"<script", "<iframe", "<style", " style=", "href=\"javascript"} {
			if strings.Contains(low, bad) {
				t.Errorf("%q gave %s", s, body)
			}
		}
		if strings.Count(body, "<div") != strings.Count(body, "</div>") {
			t.Errorf("unbalanced: %q gave %s", s, body)
		}
	})
}

// failing is a lexer that runs out of time while its tokens are read.
type failing struct{ chroma.Lexer }

func (failing) Tokenise(string, ...chroma.TokeniseOption) (iter.Seq[chroma.Token], error) {
	return func(yield func(chroma.Token) bool) {
		yield(chroma.Token{Value: "a"})
		panic("match timeout")
	}, nil
}

func TestTokensSurviveAFailingLexer(t *testing.T) {
	if got := Tokens(failing{lexers.Get("bash")}, "ls\n"); got != nil {
		t.Errorf("a failing lexer gave %v", got)
	}
	if got := Tokens(lexers.Get("bash"), "ls\n"); chroma.Stringify(got...) != "ls\n" {
		t.Errorf("a working lexer gave %v", got)
	}
}
