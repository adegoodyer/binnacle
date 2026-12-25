package bn

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Machine is what bn needs of the machine it runs on. Tests have their own.
type Machine struct {
	Getenv   func(string) string
	LookPath func(string) (string, error)
	Run      func(stdin []byte, name string, args ...string) error // waits for the command
	Terminal io.Writer                                             // where an escape code reaches the terminal
	OS       string
}

// ThisMachine is the real one.
func ThisMachine(out io.Writer) Machine {
	return Machine{Getenv: os.Getenv, LookPath: exec.LookPath, Run: run, Terminal: out, OS: runtime.GOOS}
}

func run(stdin []byte, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if stdin != nil {
		// a clipboard tool stays running to hold what was copied, so it gets no pipe that would be waited for
		cmd.Stdin = bytes.NewReader(stdin)
		return cmd.Run()
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr // an editor in the terminal needs all three
	return cmd.Run()
}

func (m Machine) has(name string) bool {
	_, err := m.LookPath(name)
	return err == nil
}

func (m Machine) wsl() bool { return m.Getenv("WSL_DISTRO_NAME") != "" }

// Copy puts text on the clipboard with the first way that suits the machine. Over SSH, and where there is no clipboard
// tool, it asks the terminal to (OSC 52), which reaches the machine the person is sitting at.
func (m Machine) Copy(text string) error {
	type tool struct {
		when  bool
		name  string
		args  []string
		stdin []byte
	}
	ssh := m.Getenv("SSH_CONNECTION") != "" || m.Getenv("SSH_TTY") != ""
	for _, t := range []tool{
		{m.wsl(), "clip.exe", nil, utf16LE(text)},
		{m.Getenv("WAYLAND_DISPLAY") != "", "wl-copy", nil, []byte(text)},
		{m.Getenv("DISPLAY") != "", "xclip", []string{"-selection", "clipboard"}, []byte(text)},
		{m.OS == "darwin", "pbcopy", nil, []byte(text)},
	} {
		if !ssh && t.when && m.has(t.name) && m.Run(t.stdin, t.name, t.args...) == nil {
			return nil
		}
	}
	_, err := fmt.Fprintf(m.Terminal, "\x1b]52;c;%s\x07", base64.StdEncoding.EncodeToString([]byte(text)))
	return err
}

// utf16LE is text as clip.exe reads it without mistaking its accents and symbols for another code page.
func utf16LE(s string) []byte {
	out := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

func isWebAddress(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// Open opens a link in the default browser.
func (m Machine) Open(link string) error {
	if !isWebAddress(link) {
		return fmt.Errorf("%q isn't a web address", link)
	}
	names := []string{"xdg-open"}
	switch {
	case m.OS == "darwin":
		names = []string{"open"}
	case m.wsl():
		names = []string{"wslview", "xdg-open"}
	}
	for _, n := range names {
		if m.has(n) {
			return m.Run(nil, n, link)
		}
	}
	return fmt.Errorf("no %s here to open %s with", strings.Join(names, " or "), link)
}

// Edit opens a note at a line: with cli.yaml's editor, or else VS Code, or else $VISUAL or $EDITOR.
func (m Machine) Edit(template, root, path string, line int) error {
	line = max(line, 1)
	if template == "" {
		if m.has("code") {
			template = "code {root} --goto {path}:{line}"
		} else {
			template = "vi"
			for _, v := range []string{"EDITOR", "VISUAL"} {
				if e := strings.TrimSpace(m.Getenv(v)); e != "" {
					template = e
				}
			}
			template += " +{line} {path}"
		}
	}
	// split before the paths go in, so a space in one never makes two arguments
	args := strings.Fields(template)
	fill := strings.NewReplacer("{root}", root, "{path}", path, "{line}", strconv.Itoa(line))
	for i := range args {
		args[i] = fill.Replace(args[i])
	}
	if !m.has(args[0]) {
		return fmt.Errorf("the editor %q isn't installed - editor: in cli.yaml sets another", args[0])
	}
	if err := m.Run(nil, args[0], args[1:]...); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("%s: %w", filepath.Base(args[0]), err)
		}
		return err
	}
	return nil
}
