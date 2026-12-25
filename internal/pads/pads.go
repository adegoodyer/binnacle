// Package pads keeps a few named scratch pads as markdown files in a folder, with a version check so that two tabs or
// devices can't overwrite each other, and a trash that holds deleted pads for a month.
package pads

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// MaxSize is the most a pad holds, in bytes.
	MaxSize = 256 << 10
	// MaxPads is the most pads there can be.
	MaxPads = 20
	// First is the pad that exists from the start.
	First = "scratch"
	// keep is how long a deleted pad can be brought back.
	keep = 30 * 24 * time.Hour
)

var (
	ErrName     = errors.New("a pad's name is 1 to 40 lower-case letters, digits and dashes")
	ErrTooLarge = fmt.Errorf("a pad holds at most %d KB", MaxSize>>10)
	ErrFull     = fmt.Errorf("there are already %d pads, the most there can be - delete one first", MaxPads)
	ErrExists   = errors.New("there is already a pad with that name")
	ErrNotFound = errors.New("there is no such pad")
	// ErrClash means that the pad has changed since the version a save started from. Save returns the pad as it is now.
	ErrClash = errors.New("the pad was changed somewhere else")
)

var (
	validName = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	validID   = regexp.MustCompile(`^([a-z0-9-]{1,40})\.([0-9]{1,19})$`)
)

// Pad is one pad as it is on disk.
type Pad struct {
	Name     string
	Text     string
	Version  string // changes whenever the text does
	Modified time.Time
}

// Store is a folder of pads. One process may use a folder at a time.
type Store struct {
	dir, trash string
	mu         sync.RWMutex
	now        func() time.Time
}

// Open prepares the pads folder inside dataDir and makes the first pad if there are none.
func Open(dataDir string) (*Store, error) {
	s := &Store{dir: filepath.Join(dataDir, "pads"), now: time.Now}
	s.trash = filepath.Join(s.dir, ".trash")
	if err := os.MkdirAll(s.trash, 0o750); err != nil {
		return nil, fmt.Errorf("pads: %w", err)
	}
	// what a save left behind when the process was killed in the middle of it
	left, err := filepath.Glob(filepath.Join(s.dir, ".save-*"))
	if err != nil {
		return nil, fmt.Errorf("pads: %w", err)
	}
	for _, f := range left {
		if err := os.Remove(f); err != nil {
			return nil, fmt.Errorf("pads: %w", err)
		}
	}
	names, err := s.names()
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		if _, err := s.Create(First, ""); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// List is every pad, by name.
func (s *Store) List() ([]Pad, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names, err := s.names()
	if err != nil {
		return nil, err
	}
	out := make([]Pad, 0, len(names))
	for _, n := range names {
		p, err := s.read(n)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// Get is one pad.
func (s *Store) Get(name string) (Pad, error) {
	if !validName.MatchString(name) {
		return Pad{}, ErrName
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.read(name)
}

// Create makes a new pad.
func (s *Store) Create(name, text string) (Pad, error) {
	if err := check(name, text); err != nil {
		return Pad{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.room(name); err != nil {
		return Pad{}, err
	}
	return s.write(name, text)
}

// Save replaces a pad's text if it is still at the version the edit started from. When it isn't, nothing is written and
// the pad as it is now comes back with ErrClash.
func (s *Store) Save(name, text, version string) (Pad, error) {
	if err := check(name, text); err != nil {
		return Pad{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.read(name)
	if err != nil {
		return Pad{}, err
	}
	if p.Text == text { // a save sent twice, because its answer was lost, isn't a clash
		return p, nil
	}
	if p.Version != version {
		return p, ErrClash
	}
	return s.write(name, text)
}

// Delete moves a pad to the trash and returns the id that Restore takes.
func (s *Store) Delete(name string) (string, error) {
	if !validName.MatchString(name) {
		return "", ErrName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ""
	for at := s.now().UnixNano(); ; at++ { // never over another deleted pad of the same name, even if the clock is set back
		id = name + "." + strconv.FormatInt(at, 10)
		if _, err := os.Lstat(filepath.Join(s.trash, id+".md")); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return "", fmt.Errorf("pads: %w", err)
		}
	}
	if err := os.Rename(s.path(name), filepath.Join(s.trash, id+".md")); err != nil {
		return "", missing(err)
	}
	return id, errors.Join(syncDir(s.trash), syncDir(s.dir))
}

// Restore brings a deleted pad back under its own name.
func (s *Store) Restore(id string) (Pad, error) {
	m := validID.FindStringSubmatch(id)
	if m == nil {
		return Pad{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	from := filepath.Join(s.trash, id+".md")
	if _, err := os.Stat(from); err != nil {
		return Pad{}, missing(err)
	}
	if err := s.room(m[1]); err != nil {
		return Pad{}, err
	}
	if err := os.Rename(from, s.path(m[1])); err != nil {
		return Pad{}, missing(err)
	}
	if err := errors.Join(syncDir(s.dir), syncDir(s.trash)); err != nil {
		return Pad{}, err
	}
	return s.read(m[1])
}

// Empty removes the pads that were deleted more than 30 days ago, and says how many.
func (s *Store) Empty() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := os.ReadDir(s.trash)
	if err != nil {
		return 0, fmt.Errorf("pads: %w", err)
	}
	n := 0
	for _, f := range files {
		m := validID.FindStringSubmatch(strings.TrimSuffix(f.Name(), ".md"))
		if m == nil {
			continue // not ours
		}
		at, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil || s.now().Sub(time.Unix(0, at)) <= keep {
			continue
		}
		if err := os.Remove(filepath.Join(s.trash, f.Name())); err != nil {
			return n, fmt.Errorf("pads: %w", err)
		}
		n++
	}
	return n, nil
}

// Imported is what became of one pad in an import.
type Imported struct {
	From string // its name in the file
	Name string // the pad that holds it now
	Same bool   // it was here already, so nothing was written
}

// Import adds pads without ever replacing one that has text. A pad whose name is taken becomes "<name>-imported", one
// that is already here word for word is left alone, and an empty pad is filled. When they don't all fit, none is added.
func (s *Store) Import(list []Pad) ([]Imported, error) {
	for _, p := range list {
		if err := check(p.Name, p.Text); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := s.names()
	if err != nil {
		return nil, err
	}
	have := make(map[string]string, len(names))
	for _, n := range names {
		p, err := s.read(n)
		if err != nil {
			return nil, err
		}
		have[n] = p.Text
	}
	out := make([]Imported, 0, len(list))
	for _, p := range list {
		done := Imported{From: p.Name}
		for i := 0; ; i++ {
			done.Name = another(p.Name, i)
			text, taken := have[done.Name]
			if taken && text == p.Text {
				done.Same = true
				break
			}
			if !taken || text == "" {
				have[done.Name] = p.Text
				break
			}
		}
		out = append(out, done)
	}
	if len(have) > MaxPads {
		return nil, fmt.Errorf("%w: there would be %d pads with these, and the most there can be is %d - delete some first", ErrZip, len(have), MaxPads)
	}
	for i, d := range out {
		if d.Same {
			continue
		}
		if _, err := s.write(d.Name, list[i].Text); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// another is the name an import tries: its own, then "-imported", then "-imported-2" and so on, cut to fit.
func another(name string, try int) string {
	end := ""
	if try > 0 {
		end = "-imported"
	}
	if try > 1 {
		end += "-" + strconv.Itoa(try)
	}
	return name[:min(len(name), 40-len(end))] + end
}

// Purge removes every pad and everything in the trash for good, and leaves an empty first pad.
func (s *Store) Purge() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := s.names()
	if err != nil {
		return err
	}
	files := make([]string, 0, len(names))
	for _, n := range names {
		files = append(files, s.path(n))
	}
	trash, err := os.ReadDir(s.trash)
	if err != nil {
		return fmt.Errorf("pads: %w", err)
	}
	for _, f := range trash {
		if validID.MatchString(strings.TrimSuffix(f.Name(), ".md")) {
			files = append(files, filepath.Join(s.trash, f.Name()))
		}
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			return fmt.Errorf("pads: %w", err)
		}
	}
	if err := syncDir(s.trash); err != nil {
		return err
	}
	_, err = s.write(First, "")
	return err
}

func check(name, text string) error {
	if !validName.MatchString(name) {
		return ErrName
	}
	if len(text) > MaxSize {
		return ErrTooLarge
	}
	return nil
}

// room says whether a pad of that name can be added.
func (s *Store) room(name string) error {
	names, err := s.names()
	if err != nil {
		return err
	}
	if slices.Contains(names, name) {
		return ErrExists
	}
	if len(names) >= MaxPads {
		return ErrFull
	}
	return nil
}

func (s *Store) names() ([]string, error) {
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("pads: %w", err)
	}
	var out []string
	for _, f := range files {
		n, ok := strings.CutSuffix(f.Name(), ".md")
		if ok && f.Type().IsRegular() && validName.MatchString(n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

// path is only called with a name that has been checked.
func (s *Store) path(name string) string { return filepath.Join(s.dir, name+".md") }

func (s *Store) read(name string) (Pad, error) {
	b, err := os.ReadFile(s.path(name))
	if err != nil {
		return Pad{}, missing(err)
	}
	st, err := os.Stat(s.path(name))
	if err != nil {
		return Pad{}, missing(err)
	}
	return Pad{Name: name, Text: string(b), Version: version(b), Modified: st.ModTime()}, nil
}

// write puts the text in a file beside the pad, waits for the disk to have it and renames it over the pad, so that a
// crash leaves the old text or the new and never a mixture.
func (s *Store) write(name, text string) (Pad, error) {
	f, err := os.CreateTemp(s.dir, ".save-*")
	if err != nil {
		return Pad{}, fmt.Errorf("pads: %w", err)
	}
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), s.path(name))
	}
	if err != nil {
		return Pad{}, fmt.Errorf("pads: %w", errors.Join(err, os.Remove(f.Name())))
	}
	if err := syncDir(s.dir); err != nil {
		return Pad{}, err
	}
	return s.read(name)
}

func version(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func missing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	return fmt.Errorf("pads: %w", err)
}

// syncDir makes a rename in the folder last through a power cut.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("pads: %w", err)
	}
	if err := errors.Join(d.Sync(), d.Close()); err != nil {
		return fmt.Errorf("pads: %w", err)
	}
	return nil
}
