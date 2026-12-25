package render

import (
	"strings"
	"testing"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// A line says how far in it starts, for wrapping.
func TestIndent(t *testing.T) {
	out, err := Note(refs.Parse("note.md", "```yaml\na:\n    b: 1\n"+strings.Repeat(" ", 30)+"c: 2\n```"), Links{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<span class="tx">`, `<span class="tx in4">`, `<span class="tx in12">`} {
		if !strings.Contains(string(out.HTML), want) {
			t.Errorf("no %s in %s", want, out.HTML)
		}
	}
}

// A drawing is marked, so that a small screen doesn't wrap its lines.
func TestDrawing(t *testing.T) {
	for text, want := range map[string]bool{
		"```\napp\n├── main.go\n└── go.mod\n```":     true,
		"```bash\nkubectl get pods | grep demo\n```": false,
		"```yaml\nname: demo # - + |\n```":           false,
	} {
		out, err := Note(refs.Parse("note.md", text), Links{})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(out.HTML), "code-art"); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}
