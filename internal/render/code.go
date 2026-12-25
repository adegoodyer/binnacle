package render

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// maxHighlight is the most code coloured in one block. A longer one is a dump, and is shown plain.
const maxHighlight = 64 << 10

// shells are the languages whose lines are commands, each copied on its own. Any other block is copied whole, since a
// line of YAML or Go is little use by itself.
var shells = []string{"", "bash", "sh", "shell", "zsh", "fish", "console", "shell-session", "powershell", "ps1", "cmd", "bat"}

// code is a code block: a row for each line, with its id and its copy button.
func (r *note) code(lines []string, first int, lang string) string {
	shell := slices.Contains(shells, lang)
	coloured := highlight(lines, lang)
	copies := make([]string, len(lines))
	if shell {
		copies = commands(lines)
	}
	var b strings.Builder
	if slices.ContainsFunc(lines, drawing) {
		b.WriteString(`<div class="code code-art">`)
	} else {
		b.WriteString(`<div class="code">`)
	}
	if !shell {
		b.WriteString(copyButton(strings.Join(lines, "\n"), "cp cp-all"))
	}
	b.WriteString(`<div class="code-in" tabindex="0" role="group" aria-label="Code">`)
	for i := range lines {
		b.WriteString(`<div class="ln"`)
		if id := r.lineID(first + i); id != "" {
			b.WriteString(` id="` + id + `"`)
		}
		b.WriteString(`><span class="tx` + indent(lines[i]) + `">` + coloured[i] + "\n</span>")
		if copies[i] != "" {
			b.WriteString(copyButton(copies[i], "cp"))
		}
		b.WriteString("</div>")
	}
	b.WriteString("</div></div>")
	return b.String()
}

// indent is the class for how far in a line starts, up to 12 columns, so that the rest of it can wrap to the same place.
func indent(line string) string {
	n := len(line) - len(strings.TrimLeft(line, " "))
	if n == 0 {
		return ""
	}
	return " in" + strconv.Itoa(min(n, 12))
}

// drawing says whether a line has box-drawing characters, as a tree or a diagram does. Its lines only make sense above one
// another, so a small screen scrolls such a block where it wraps any other.
func drawing(line string) bool {
	return strings.ContainsFunc(line, func(c rune) bool { return c >= '\u2500' && c <= '\u257f' })
}

func copyButton(text, class string) string {
	name := text
	if i := strings.IndexByte(name, '\n'); i >= 0 {
		name = "the " + strconv.Itoa(strings.Count(name, "\n")+1) + " lines"
	}
	if c := []rune(name); len(c) > 80 {
		name = string(c[:80]) + "..."
	}
	return `<button type="button" class="` + class + `" data-copy="` + html.EscapeString(text) + `" aria-label="Copy ` +
		html.EscapeString(name) + `"><svg aria-hidden="true"><use href="#i-copy"></use></svg><span>Copy</span></button>`
}

var heredoc = regexp.MustCompile(`<<-?\s*["']?([A-Za-z_][A-Za-z0-9_]*)["']?`)

// Copy is what copying one line of a note gives: a command as its copy button has it, the one `code span` of any other
// line, or the line itself.
func Copy(f *refs.File, line int) string {
	i := line - 1
	if i < 0 || i >= len(f.Lines) {
		return ""
	}
	if !f.Code[i] {
		if m := span.FindAllStringSubmatch(f.Lines[i], 2); len(m) == 1 {
			return m[0][1]
		}
		return strings.TrimSpace(f.Lines[i])
	}
	from, to := i, i+1
	for from > 0 && f.Code[from-1] {
		from--
	}
	for to < len(f.Lines) && f.Code[to] {
		to++
	}
	lang := ""
	if from > 0 {
		lang, _, _ = strings.Cut(strings.TrimLeft(f.Lines[from-1], " \t`~"), " ")
	}
	if slices.Contains(shells, strings.ToLower(lang)) {
		// a later line of a command over several lines belongs to its first
		all := commands(f.Lines[from:to])
		for n := i - from; n >= 0; n-- {
			if c := all[n]; c != "" && (n == i-from || strings.Count(c, "\n") >= i-from-n) {
				return c
			}
		}
	}
	return strings.TrimSpace(f.Lines[i])
}

var span = regexp.MustCompile("`([^`]+)`")

// commands is what each line's copy button copies, by qr's rule: the line without its trailing comment, and nothing
// for a blank line or a comment. A command that runs over several lines - a \ at the end, or a here-document - is
// copied whole from its first line.
func commands(lines []string) []string {
	out := make([]string, len(lines))
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		start := i
		for strings.HasSuffix(lines[i], `\`) && i+1 < len(lines) {
			i++
		}
		if m := heredoc.FindStringSubmatch(lines[i]); m != nil {
			for n := i + 1; n < len(lines); n++ {
				if strings.TrimSpace(lines[n]) == m[1] {
					i = n
					break
				}
			}
		}
		if i == start {
			out[start] = strings.TrimSpace(withoutComment(strings.TrimPrefix(t, "$ ")))
		} else {
			out[start] = strings.TrimLeft(strings.Join(lines[start:i+1], "\n"), " \t")
		}
	}
	return out
}

// withoutComment drops a "# comment" from the end of a command - not a # inside quotes, or one that is part of a word.
func withoutComment(s string) string {
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && quote != '\'':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '#' && i > 0 && (s[i-1] == ' ' || s[i-1] == '\t') && (i+1 == len(s) || s[i+1] == ' '):
			return strings.TrimRight(s[:i], " \t")
		}
	}
	return s
}

// highlight is each line's HTML. Four quiet classes are enough to read code by: comments, strings, keywords and names.
func highlight(lines []string, lang string) []string {
	plain := make([]string, len(lines))
	size := 0
	for i, l := range lines {
		plain[i] = html.EscapeString(l)
		size += len(l) + 1
	}
	if lang == "" { // most blocks with no language are commands, and a comment reads better dimmed
		lang = "bash"
	}
	lexer := lexers.Get(lang)
	if lexer == nil || size > maxHighlight {
		return plain
	}
	text := strings.Join(lines, "\n") + "\n"
	tokens := Tokens(lexer, text)
	if chroma.Stringify(tokens...) != text {
		return plain // a lexer that changes the text can't be trusted to show it
	}
	out := make([]string, len(lines))
	i := 0
	for toks := range chroma.SplitTokensIntoLines(slices.Values(tokens)) {
		if i >= len(lines) {
			break
		}
		var b strings.Builder
		for _, t := range toks {
			v := html.EscapeString(strings.TrimRight(t.Value, "\n"))
			if c := class(t.Type); c != "" && v != "" {
				b.WriteString(`<span class="` + c + `">` + v + `</span>`)
			} else {
				b.WriteString(v)
			}
		}
		out[i] = b.String()
		i++
	}
	return out
}

// Tokens is the text cut up by a lexer, or nil when the lexer fails. One that runs out of time panics while its tokens
// are read, which must not stop a page or bn's screen over a code block's colours.
func Tokens(lexer chroma.Lexer, text string) (out []chroma.Token) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	it, err := chroma.Coalesce(lexer).Tokenise(text)
	if err != nil {
		return nil
	}
	return slices.Collect(it)
}

func class(t chroma.TokenType) string {
	switch {
	case t.InCategory(chroma.Comment) && t != chroma.CommentPreproc:
		return "c-c"
	case t.InSubCategory(chroma.LiteralString):
		return "c-s"
	case t.InCategory(chroma.Keyword):
		return "c-k"
	case t == chroma.NameTag || t == chroma.NameFunction || t == chroma.NameAttribute:
		return "c-n"
	}
	return ""
}
