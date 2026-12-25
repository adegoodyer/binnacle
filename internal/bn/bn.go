package bn

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

// Options are one run of bn.
type Options struct {
	Words    []string // the search to start with
	Sections bool     // start on the every section tab
	Web      bool     // open the web app, and no search
	Home     string
	Machine  Machine
	Err      io.Writer // where a problem that doesn't stop bn is said
}

// Run opens the search, and does what was chosen in it once the terminal is as it was. A single word that is the name of
// one page opens that page straight away.
func Run(o Options) error {
	c, err := ReadConfig(ConfigPath(o.Machine.Getenv, o.Home), o.Home)
	if err != nil {
		return err
	}
	if o.Web {
		if c.Web == "" {
			return fmt.Errorf("add the web app's address to %s, for example:\n\nweb: https://binnacle.example.internal", ConfigPath(o.Machine.Getenv, o.Home))
		}
		return o.Machine.Open(c.Web)
	}
	theme := c.Theme
	if t := o.Machine.Getenv("BINNACLE_THEME"); t != "" {
		theme = t
	}
	if theme != "" && !knownTheme(theme) {
		return fmt.Errorf("there is no code theme called %q - https://xyproto.github.io/splash/docs/ shows them all", theme)
	}
	src := Load(c)
	state := UsagePath(o.Machine.Getenv, o.Home)
	if !o.Sections && len(o.Words) == 1 {
		if f := src.PageNamed(o.Words[0]); f != nil {
			root, file := src.where(f)
			if err := o.Machine.Edit(c.Editor, root, file, 1); err != nil {
				return err
			}
			remember(o.Err, state, "ref:"+f.Source+"/"+f.Path+"#")
			return nil
		}
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return errors.New("the search needs a terminal")
	}
	tab := tabPages
	if o.Sections {
		tab = tabSections
	}
	m := newModel(src, forSearch(readUsage(state)), theme, tab, strings.Join(o.Words, " "))
	if _, err := tea.NewProgram(m).Run(); err != nil {
		return err
	}
	return m.chosen.do(src, c, o, state)
}

func (a action) do(src *Sources, c Config, o Options, state string) error {
	var err error
	switch a.kind {
	case "":
		return nil
	case "open":
		err = o.Machine.Open(a.row.url)
	case "edit":
		root, file := src.where(a.row.file)
		line := a.row.selected(a.match)
		if line == 0 {
			line = a.row.section.Start
		}
		err = o.Machine.Edit(c.Editor, root, file, line)
	case "copy":
		err = o.Machine.Copy(a.row.copied(a.match))
	}
	if err != nil {
		return err
	}
	remember(o.Err, state, a.row.rid)
	return nil
}

// remember records a use. Failing to only costs the order of later results, so it is said and nothing more.
func remember(w io.Writer, state, rid string) {
	if err := recordUse(state, rid, time.Now()); err != nil {
		fmt.Fprintln(w, "bn: this use wasn't recorded:", err)
	}
}
