package bn

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adegoodyer/binnacle/internal/refs"
	"github.com/adegoodyer/binnacle/internal/search"
)

const (
	keys      = "tab next · enter open · ctrl-c copy · esc quit"
	labelWide = 34  // the most the label's column is padded to, as qr has it
	labelThin = 14  // and the least, so that it doesn't jump about while typing
	sideBySid = 120 // from this wide the preview is beside the list, and under it on a narrower terminal
	above     = 3   // the lines kept above the selected one in the preview
)

var tabNames = []string{"pages", "every section"}

// action is what was chosen, done once the screen is given back.
type action struct {
	kind  string // "open", "edit" or "copy"; empty = nothing
	row   row
	match int
}

type model struct {
	src   *Sources
	usage map[string]search.Usage
	theme string
	now   func() time.Time

	tab    int
	input  textinput.Model
	rows   []row
	note   string // why a kind of result can't be found, or why nothing was copied
	at     int    // the selected row
	top    int    // the first row on the screen
	match  int    // the selected match in it
	scroll int    // how far the preview was scrolled by hand from where it would be

	wide, high int
	drawnFor   string // the row the preview below was drawn for
	drawn      []drawn
	chosen     action
}

func newModel(src *Sources, usage map[string]search.Usage, theme string, tab int, query string) *model {
	in := textinput.New()
	in.Prompt = "> "
	in.SetVirtualCursor(false)
	in.CharLimit = search.MaxQuery
	in.SetValue(query)
	in.CursorEnd()
	in.Focus()
	m := &model{src: src, usage: usage, theme: theme, now: time.Now, tab: tab, input: in, wide: 80, high: 24}
	m.look()
	return m
}

func (m *model) Init() tea.Cmd { return nil }

// look finds the rows for what is typed, and goes to the first.
func (m *model) look() {
	m.rows, m.note = m.src.find(m.tab, m.input.Value(), m.usage, m.now())
	m.top = 0
	m.to(0)
}

// to selects a row, at its best match. The list goes round at its ends.
func (m *model) to(i int) {
	m.at, m.match, m.scroll = 0, 0, 0
	if n := len(m.rows); n > 0 {
		m.at = (i%n + n) % n
		m.match = m.rows[m.at].best()
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.wide, m.high = msg.Width, msg.Height
		return m, nil
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m.typed(msg)
}

func (m *model) typed(msg tea.Msg) (tea.Model, tea.Cmd) {
	was := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != was {
		m.look()
	}
	return m, cmd
}

func (m *model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.note != "" && len(m.rows) > 0 {
		m.note = ""
	}
	switch k.String() {
	case "esc":
		return m, tea.Quit
	case "enter":
		if len(m.rows) == 0 {
			return m, nil
		}
		kind := "edit"
		if m.rows[m.at].file == nil {
			kind = "open"
		}
		m.chosen = action{kind, m.rows[m.at], m.match}
		return m, tea.Quit
	case "ctrl+c":
		if len(m.rows) == 0 {
			return m, tea.Quit // nothing to copy, and the key that always stops a program
		}
		if m.rows[m.at].copied(m.match) == "" {
			m.note = "nothing to copy here"
			return m, nil
		}
		m.chosen = action{"copy", m.rows[m.at], m.match}
		return m, tea.Quit
	case "tab":
		m.step(1)
	case "shift+tab":
		m.step(-1)
	case "down", "ctrl+n":
		m.to(m.at + 1)
	case "up", "ctrl+p":
		m.to(m.at - 1)
	case "pgdown":
		m.to(min(m.at+m.listHigh(), max(len(m.rows)-1, 0)))
	case "pgup":
		m.to(max(m.at-m.listHigh(), 0))
	case "shift+down":
		m.scroll++
	case "shift+up":
		m.scroll--
	case "ctrl+right", "ctrl+left":
		m.tab = (m.tab + 1) % len(tabNames) // there are two, so both ways are the same
		m.look()
	default:
		return m.typed(k)
	}
	return m, nil
}

// step goes to the next match, round every one in the row from its best, and then on to the next row.
func (m *model) step(by int) {
	if len(m.rows) == 0 {
		return
	}
	r := m.rows[m.at]
	n, best := len(r.matches), r.best()
	if n > 1 {
		next := (m.match + by + n) % n
		if by > 0 && next != best || by < 0 && m.match != best {
			m.match, m.scroll = next, 0
			return
		}
	}
	m.to(m.at + by)
}

// The screen: the tabs, the search, the list with the preview beside or under it, and the keys.
func (m *model) beside() bool { return m.wide >= sideBySid }

func (m *model) listWide() int {
	if m.beside() {
		return m.wide * 2 / 5
	}
	return m.wide
}

func (m *model) bodyHigh() int { return max(m.high-3-m.footHigh(), 2) }

func (m *model) footHigh() int { return 1 + len(m.src.problems) }

func (m *model) listHigh() int {
	if m.beside() {
		return m.bodyHigh()
	}
	return max(m.bodyHigh()*2/5, 1)
}

func (m *model) View() tea.View {
	var b strings.Builder
	b.WriteString(m.tabs() + "\n")
	count := fmt.Sprintf("%s%d%s", dim, len(m.rows), reset)
	m.input.SetWidth(max(m.wide-14, 5))
	b.WriteString(m.across(m.input.View(), m.wide-8) + ansi.Truncate(count, 8, "") + "\n")

	list, high := m.list(), m.bodyHigh()
	if m.beside() {
		left := m.listWide()
		pre := m.preview(m.wide-left, high)
		for i := range high {
			line := ""
			if i < len(list) {
				line = list[i]
			}
			b.WriteString(m.across(line, left) + pre[i] + "\n")
		}
	} else {
		for i := range m.listHigh() {
			if i < len(list) {
				b.WriteString(list[i])
			}
			b.WriteString("\n")
		}
		for _, l := range m.preview(m.wide, high-m.listHigh()) {
			b.WriteString(l + "\n")
		}
	}
	foot := dim + keys + reset
	if m.note != "" {
		foot = yellow + clean(m.note) + reset + dim + " · " + keys + reset
	}
	b.WriteString("\n" + ansi.Truncate(foot, m.wide, "…"))
	for _, p := range m.src.problems {
		b.WriteString("\n" + ansi.Truncate(yellow+clean(p)+reset, m.wide, "…"))
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	v.WindowTitle = "bn"
	if c := m.input.Cursor(); c != nil {
		c.Y = 1
		v.Cursor = c
	}
	return v
}

func (m *model) tabs() string {
	var b strings.Builder
	for i, n := range tabNames {
		if i == m.tab {
			b.WriteString(invert + " " + n + " " + reset + " ")
		} else {
			b.WriteString(dim + " " + n + " " + reset + " ")
		}
	}
	return ansi.Truncate(b.String()+" "+dim+"ctrl ←/→"+reset, m.wide, "")
}

// across cuts or pads a line to a width.
func (m *model) across(s string, wide int) string {
	s = ansi.Truncate(s, wide, "…")
	return s + reset + strings.Repeat(" ", max(wide-ansi.StringWidth(s), 0))
}

// list is the rows on the screen, scrolled so that the selected one is among them.
func (m *model) list() []string {
	high := m.listHigh()
	m.top = max(min(m.top, m.at, len(m.rows)-high), m.at-high+1, 0)
	if len(m.rows) == 0 {
		return []string{"  " + dim + "nothing found" + reset}
	}
	column := labelThin
	for _, r := range m.rows {
		column = max(column, ansi.StringWidth(clean(r.label))+2)
	}
	column = min(column, labelWide)
	var out []string
	for i := m.top; i < min(m.top+high, len(m.rows)); i++ {
		r := m.rows[i]
		label, text := clean(r.label), clean(r.text)
		// a long path gives way at its start, because its end and the heading tell notes apart
		if w, most := ansi.StringWidth(label), max(m.listWide()*3/5, 10); w > most {
			label = ansi.TruncateLeft(label, w-most+1, "…")
		}
		if i == m.at && r.file != nil {
			if l := r.selected(m.match); l > 0 && len(r.matches) > 0 {
				text = clean(strings.TrimSpace(r.file.Lines[l-1]))
			}
		}
		pad := strings.Repeat(" ", max(column-ansi.StringWidth(label), 1))
		line := "  " + cyan + label + plain + pad + dim + text + reset
		if i == m.at {
			line = bold + yellow + "▌ " + reset + bold + cyan + label + reset + pad + text
		}
		out = append(out, ansi.Truncate(line, m.listWide()-1, "…")+reset)
	}
	return out
}

// preview is a box with the selected row in it, high lines tall.
func (m *model) preview(wide, high int) []string {
	inner := max(wide-3, 1)
	title, body, at := "", []string(nil), -1
	if len(m.rows) > 0 {
		r := m.rows[m.at]
		if r.file == nil {
			body = []string{"  " + bold + clean(r.label) + reset, "", "  " + clean(r.url)}
		} else {
			if m.drawnFor != r.rid {
				m.drawn, m.drawnFor = draw(r.file, r.section, m.theme), r.rid
			}
			q, _ := search.Prefix(m.input.Value())
			body, at = fit(m.drawn, inner, r.selected(m.match), marker(search.Words(q)))
			if n := len(r.matches); n > 1 {
				title = fmt.Sprintf(" %d/%d ", m.match+1, n)
			}
		}
	}
	rows := max(high-2, 0)
	from := 0
	// with nothing typed a page starts at its top
	if at > above && len(m.rows[m.at].matches) > 0 {
		from = at - above
	}
	last := max(len(body)-rows, 0)
	from = min(from, last)
	m.scroll = max(min(m.scroll, last-from), -from)
	from += m.scroll

	line := max(wide-2-ansi.StringWidth(title), 0)
	out := []string{dim + "╭" + strings.Repeat("─", line) + reset + title + dim + "╮" + reset}
	for i := range rows {
		text := ""
		if from+i < len(body) {
			text = body[from+i]
		}
		out = append(out, dim+"│"+reset+" "+m.across(text, inner)+dim+"│"+reset)
	}
	return append(out, dim+"╰"+strings.Repeat("─", max(wide-2, 0))+"╯"+reset)[:max(high, 0)]
}

// where is a note's folder and file.
func (s *Sources) where(f *refs.File) (root, file string) {
	src := s.source(f)
	return src.Path, filepath.Join(src.Path, filepath.FromSlash(f.Path))
}
