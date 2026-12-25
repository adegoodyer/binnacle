package bn

import (
	"regexp"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/formatters"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/charmbracelet/x/ansi"

	"github.com/adegoodyer/binnacle/internal/refs"
	"github.com/adegoodyer/binnacle/internal/render"
)

// The preview is drawn a line at a time, so each line on the screen is known to come from one line of the note: that is
// what lets it scroll to the selected line and mark it. The colours are the terminal's own sixteen, which suit whatever
// background it has.
const (
	reset  = "\x1b[0m"
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	noBold = "\x1b[22m"
	italic = "\x1b[3m"
	noItal = "\x1b[23m"
	under  = "\x1b[4m"
	noUndr = "\x1b[24m"
	invert = "\x1b[7m"
	noInv  = "\x1b[27m"
	yellow = "\x1b[33m"
	cyan   = "\x1b[36m"
	plain  = "\x1b[39m"
	head1  = "\x1b[1;35m"
	head2  = "\x1b[1;36m"
	head3  = "\x1b[1;34m"
)

// drawn is one line on the screen and the line of the note it came from, 0 for a gap or a rule.
type drawn struct {
	from int
	text string
}

var (
	inlineCode = regexp.MustCompile("`([^`]+)`")
	inlineBold = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	inlineLink = regexp.MustCompile(`!?\[([^\]]+)\]\([^)]*\)`)
	bullet     = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	quote      = regexp.MustCompile(`^\s*>\s?(.*)$`)
	headLine   = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.*?)(?:\s+#+)?\s*$`)
	contents   = regexp.MustCompile(`^\s*([-*+]|[0-9]+[.)])\s+\[.*\]\(#[^)]*\)\s*$`)
	tableRule  = regexp.MustCompile(`^[|:\s-]+$`)
	escapes    = regexp.MustCompile("\x1b\\[[0-9;]*m")
	badControl = regexp.MustCompile("[\x00-\x08\x0b-\x1f\x7f\u0080-\u009f]")
)

// clean is a note's line made safe to print: tabs become spaces, and control characters, which could move the cursor or
// change the terminal, are taken out.
func clean(s string) string {
	return badControl.ReplaceAllString(strings.ReplaceAll(s, "\t", "    "), "")
}

// inline formats `code`, **bold** and [links](url), leaving what is inside code alone.
func inline(s string) string {
	style := func(t string) string {
		t = inlineBold.ReplaceAllString(t, bold+"$1"+noBold)
		return inlineLink.ReplaceAllString(t, under+"$1"+noUndr)
	}
	var b strings.Builder
	at := 0
	for _, m := range inlineCode.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(style(s[at:m[0]]))
		b.WriteString(yellow + s[m[2]:m[3]] + plain)
		at = m[1]
	}
	b.WriteString(style(s[at:]))
	return b.String()
}

// draw formats a section's lines, or a whole note's, without wrapping them.
func draw(f *refs.File, sec refs.Section, theme string) []drawn {
	var out []drawn
	gap := func() {
		if n := len(out); n > 0 && out[n-1].text != "" {
			out = append(out, drawn{})
		}
	}
	add := func(from int, text string) { out = append(out, drawn{from, text}) }
	for i := sec.Start - 1; i < sec.End; i++ {
		l := clean(f.Lines[i])
		t := strings.TrimSpace(l)
		if f.Code[i] {
			to := i
			for to < sec.End && f.Code[to] {
				to++
			}
			lang := ""
			if i > 0 {
				lang, _, _ = strings.Cut(strings.TrimLeft(f.Lines[i-1], " \t`~"), " ")
			}
			for n, c := range highlight(f.Lines[i:to], lang, theme) {
				add(i+n+1, "  "+c)
			}
			gap()
			i = to - 1
			continue
		}
		switch {
		case t == "":
			gap()
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"), contents.MatchString(l), strings.HasPrefix(t, "<!--"):
			// fences, the page's own contents and comments aren't shown
		case strings.HasPrefix(t, "|"):
			to := i
			for to < sec.End && !f.Code[to] && strings.HasPrefix(strings.TrimSpace(f.Lines[to]), "|") {
				to++
			}
			out = append(out, table(f.Lines[i:to], i+1)...)
			i = to - 1
		default:
			if m := headLine.FindStringSubmatch(l); m != nil {
				gap()
				text := inline(m[2])
				wide := ansi.StringWidth(text)
				switch len(m[1]) {
				case 1:
					add(i+1, head1+text+reset)
					add(0, dim+strings.Repeat("═", wide)+reset)
				case 2:
					add(i+1, head2+text+reset)
					add(0, dim+strings.Repeat("─", wide)+reset)
				default:
					add(i+1, head3+text+reset)
				}
				continue
			}
			if m := quote.FindStringSubmatch(l); m != nil {
				add(i+1, yellow+"│"+plain+" "+italic+inline(m[1])+noItal)
				continue
			}
			if m := bullet.FindStringSubmatch(l); m != nil {
				dot := cyan + "•" + plain
				if m[1] != "" {
					dot = dim + "◦" + noBold
				}
				add(i+1, m[1]+dot+" "+inline(m[2]))
				continue
			}
			add(i+1, inline(l))
		}
	}
	for len(out) > 0 && out[len(out)-1].text == "" {
		out = out[:len(out)-1]
	}
	return out
}

// table lines up a table's columns.
func table(lines []string, first int) []drawn {
	var rows [][]string
	var width []int
	for _, l := range lines {
		l = strings.TrimSpace(clean(l))
		if tableRule.MatchString(l) {
			rows = append(rows, nil)
			continue
		}
		var cells []string
		for n, c := range splitCells(l) {
			c = inline(strings.TrimSpace(c))
			cells = append(cells, c)
			if n == len(width) {
				width = append(width, 0)
			}
			width[n] = max(width[n], ansi.StringWidth(c))
		}
		rows = append(rows, cells)
	}
	out := make([]drawn, len(rows))
	for r, cells := range rows {
		var b strings.Builder
		for n, w := range width {
			switch {
			case cells == nil:
				b.WriteString(dim + strings.Repeat("─", w) + noBold + "  ")
			case n < len(cells):
				c := cells[n]
				if r == 0 {
					c = bold + c + noBold
				}
				b.WriteString(c + strings.Repeat(" ", w-ansi.StringWidth(cells[n])+2))
			}
		}
		out[r] = drawn{first + r, strings.TrimRight(b.String(), " ")}
	}
	return out
}

// splitCells splits a table row at its bars, but not at an escaped one or one inside code.
func splitCells(l string) []string {
	l = strings.TrimSuffix(strings.TrimPrefix(l, "|"), "|")
	var out []string
	var cur strings.Builder
	code, escaped := false, false
	for _, r := range l {
		switch {
		case escaped:
			if r != '|' {
				cur.WriteByte('\\')
			}
			cur.WriteRune(r)
			escaped = false
			continue
		case r == '\\':
			escaped = true
			continue
		case r == '`':
			code = !code
		case r == '|' && !code:
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	if escaped {
		cur.WriteByte('\\')
	}
	return append(out, cur.String())
}

// own is the default style for code, in the terminal's own colours.
var own = chroma.MustNewStyle("terminal", chroma.StyleEntries{
	chroma.Comment:         "#ansidarkgray",
	chroma.Keyword:         "#ansipurple",
	chroma.NameBuiltin:     "#ansiteal",
	chroma.NameFunction:    "#ansiteal",
	chroma.NameTag:         "#ansipurple",
	chroma.NameAttribute:   "#ansiteal",
	chroma.NameVariable:    "#ansibrown",
	chroma.LiteralString:   "#ansidarkgreen",
	chroma.LiteralNumber:   "#ansibrown",
	chroma.GenericDeleted:  "#ansired",
	chroma.GenericInserted: "#ansigreen",
})

// highlight colours a code block, giving back exactly one line for each of its lines.
func highlight(lines []string, lang, theme string) []string {
	safe := make([]string, len(lines))
	for i, l := range lines {
		safe[i] = clean(l)
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return safe
	}
	style, format := own, formatters.TTY16
	if theme != "" {
		style, format = styles.Get(theme), formatters.TTY256
	}
	all := render.Tokens(lexer, strings.Join(safe, "\n"))
	if all == nil {
		return safe
	}
	out := make([]string, 0, len(lines))
	for tokens := range chroma.SplitTokensIntoLines(slices.Values(all)) {
		for i := range tokens {
			tokens[i].Value = strings.TrimRight(tokens[i].Value, "\n")
		}
		var b strings.Builder
		if format.Format(&b, style, slices.Values(tokens)) != nil {
			return safe
		}
		out = append(out, b.String())
	}
	for len(out) < len(lines) { // a lexer can leave out empty lines at the end
		out = append(out, "")
	}
	return out[:len(lines)]
}

// knownTheme says whether chroma has a style of that name.
func knownTheme(name string) bool { return slices.Contains(styles.Names(), name) }

// mark shows the words in reverse, in the text only and never inside a colour code.
func mark(s string, words *regexp.Regexp) string {
	if words == nil {
		return s
	}
	var b strings.Builder
	at := 0
	for _, m := range append(escapes.FindAllStringIndex(s, -1), []int{len(s), len(s)}) {
		b.WriteString(words.ReplaceAllString(s[at:m[0]], invert+"$0"+noInv))
		b.WriteString(s[m[0]:m[1]])
		at = m[1]
	}
	return b.String()
}

// marker is a pattern for the words to show in reverse, nil when there are none. One letter would mark half the page.
func marker(words []string) *regexp.Regexp {
	var parts []string
	for _, w := range words {
		if len([]rune(w)) > 1 {
			parts = append(parts, regexp.QuoteMeta(w))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return regexp.MustCompile("(?i)" + strings.Join(parts, "|"))
}

// fit wraps the preview to a width, marks the words and the selected line, and says which line on the screen the selected
// one starts on (-1 when it isn't shown).
func fit(lines []drawn, width, selected int, words *regexp.Regexp) ([]string, int) {
	var out []string
	at := -1
	for _, d := range lines {
		text := mark(d.text, words)
		hang := 0 // the rest of a wrapped line is set in from where it started, so it doesn't look like another line
		if ansi.StringWidth(text) > width-2 {
			bare := ansi.Strip(text)
			hang = min(len(bare)-len(strings.TrimLeft(bare, " "))+2, width/3)
			text = lipgloss.Wrap(text, max(width-2-hang, 1), "")
		}
		for n, t := range strings.Split(text, "\n") {
			gutter := "  "
			if n > 0 {
				gutter += strings.Repeat(" ", hang)
			}
			if n == 0 && at < 0 && selected > 0 && d.from == selected {
				at = len(out)
				gutter = bold + yellow + "▶" + reset + " "
			}
			out = append(out, gutter+t+reset)
		}
	}
	return out, at
}
