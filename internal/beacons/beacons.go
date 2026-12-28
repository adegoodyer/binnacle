// Package beacons keeps the web addresses worth finding again: each with its page's title and description, and a note
// that can hold #tags. They are one JSON file in a folder, read once at start-up and written whole on every change.
package beacons

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// Max is the most beacons there can be, the deleted ones that can still be brought back included.
	Max = 5000
	// MaxNote is the most characters in a note.
	MaxNote = 4000
	// MaxFile is the most an import can be, in bytes.
	MaxFile = 8 << 20

	maxURL         = 2048
	maxTitle       = 300
	maxDescription = 600
	keep           = 30 * 24 * time.Hour // how long a deleted beacon can be brought back
)

var (
	ErrNoURL    = errors.New("there's no web address in that - start with one, such as https://example.com")
	ErrURL      = fmt.Errorf("that address can't be saved: it has to start with http:// or https://, hold no password and be under %d characters", maxURL)
	ErrNote     = fmt.Errorf("a note holds at most %d characters", MaxNote)
	ErrFull     = fmt.Errorf("there are already %d beacons, the most there can be - delete some first", Max)
	ErrNotFound = errors.New("there is no such beacon")
	// ErrExists means that the address is saved already. Add returns the beacon that has it.
	ErrExists = errors.New("that address is already a beacon")
	// ErrClash means that the beacon has changed since the version an edit started from.
	ErrClash = errors.New("this beacon was changed somewhere else - copy your text, then open the page again")
	ErrFile  = errors.New("that isn't a file of beacons exported from binnacle")
)

// Beacon is one saved address.
type Beacon struct {
	ID          string     `json:"id"`
	URL         string     `json:"url"`
	Title       string     `json:"title,omitempty"` // empty when the page gave none
	Description string     `json:"description,omitempty"`
	Note        string     `json:"note,omitempty"` // as typed, its #tags included
	Created     time.Time  `json:"created"`
	Deleted     *time.Time `json:"deleted,omitempty"` // when it was deleted; it goes for good a month later
}

// Name is the title, or the address without its scheme when there is none.
func (b Beacon) Name() string {
	if b.Title != "" {
		return b.Title
	}
	_, rest, _ := strings.Cut(b.URL, "://")
	return strings.TrimSuffix(rest, "/")
}

// Site is the address's host, without www.
func (b Beacon) Site() string {
	u, err := url.Parse(b.URL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Host, "www.")
}

// Version changes whenever the text of the beacon does.
func (b Beacon) Version() string {
	sum := sha256.Sum256([]byte(b.Title + "\x00" + b.Description + "\x00" + b.Note))
	return hex.EncodeToString(sum[:8])
}

// a tag starts a word and has a letter in it, so "#123" is an issue and not a tag
var tag = regexp.MustCompile(`(^|[\s(])#([\p{L}\p{N}_/-]*\p{L}[\p{L}\p{N}_/-]*)`)

// Part is a piece of a note: plain text, or a tag with the text it was written as.
type Part struct{ Text, Tag string }

// Parts is the note cut at its tags, in order.
func (b Beacon) Parts() []Part {
	var out []Part
	at := 0
	for _, m := range tag.FindAllStringSubmatchIndex(b.Note, -1) {
		start := m[4] - 1 // the #
		if start > at {
			out = append(out, Part{Text: b.Note[at:start]})
		}
		out = append(out, Part{Text: b.Note[start:m[5]], Tag: strings.ToLower(b.Note[m[4]:m[5]])})
		at = m[5]
	}
	if at < len(b.Note) {
		out = append(out, Part{Text: b.Note[at:]})
	}
	return out
}

// Tags are the note's tags in lower case, each once.
func (b Beacon) Tags() []string {
	var out []string
	for _, p := range b.Parts() {
		if p.Tag != "" && !slices.Contains(out, p.Tag) {
			out = append(out, p.Tag)
		}
	}
	return out
}

// Store is the file of beacons. One process may use it at a time.
type Store struct {
	dir string
	now func() time.Time

	mu   sync.RWMutex
	list []Beacon // newest first, the deleted ones among them
}

// Open reads the beacons inside dataDir, or starts with none.
func Open(dataDir string) (*Store, error) {
	s := &Store{dir: filepath.Join(dataDir, "beacons"), now: time.Now}
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return nil, fmt.Errorf("beacons: %w", err)
	}
	// what a save left behind when the process was killed in the middle of it
	left, err := filepath.Glob(filepath.Join(s.dir, ".save-*"))
	if err != nil {
		return nil, fmt.Errorf("beacons: %w", err)
	}
	for _, f := range left {
		if err := os.Remove(f); err != nil {
			return nil, fmt.Errorf("beacons: %w", err)
		}
	}
	b, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("beacons: %w", err)
	}
	if err := json.Unmarshal(b, &s.list); err != nil {
		return nil, fmt.Errorf("beacons: %s isn't valid: %w", s.path(), err)
	}
	return s, nil
}

func (s *Store) path() string { return filepath.Join(s.dir, "beacons.json") }

// List is every beacon that isn't deleted, newest first.
func (s *Store) List() []Beacon {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Beacon, 0, len(s.list))
	for _, b := range s.list {
		if b.Deleted == nil {
			out = append(out, b)
		}
	}
	return out
}

// Add saves the address in text, with the rest of the text as its note. An address that is saved already comes back as
// it is, with ErrExists.
func (s *Store) Add(text string) (Beacon, error) {
	addr, note, err := Parse(text)
	if err != nil {
		return Beacon{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.byURL(addr); ok {
		return b, ErrExists
	}
	if len(s.list) >= Max {
		return Beacon{}, ErrFull
	}
	b := Beacon{ID: newID(), URL: addr, Note: note, Created: s.now().UTC().Truncate(time.Second)}
	return b, s.write(append([]Beacon{b}, s.list...))
}

func (s *Store) byURL(addr string) (Beacon, bool) {
	i := slices.IndexFunc(s.list, func(b Beacon) bool { return b.URL == addr && b.Deleted == nil })
	if i < 0 {
		return Beacon{}, false
	}
	return s.list[i], true
}

// Describe gives a beacon what its page says about itself, unless it has been given a title or a description since.
func (s *Store) Describe(id, title, description string) (Beacon, error) {
	return s.change(id, func(b *Beacon) error {
		if b.Title == "" && b.Description == "" {
			b.Title, b.Description = clean(title, maxTitle), clean(description, maxDescription)
		}
		return nil
	})
}

// Edit replaces a beacon's text, when it is still at the version the edit started from.
func (s *Store) Edit(id, version, title, description, note string) (Beacon, error) {
	note = tidyNote(note)
	if utf8.RuneCountInString(note) > MaxNote {
		return Beacon{}, ErrNote
	}
	return s.change(id, func(b *Beacon) error {
		if b.Version() != version {
			return ErrClash
		}
		b.Title, b.Description, b.Note = clean(title, maxTitle), clean(description, maxDescription), note
		return nil
	})
}

// Delete takes a beacon off the list. Restore can bring it back for a month.
func (s *Store) Delete(id string) error {
	_, err := s.change(id, func(b *Beacon) error {
		now := s.now().UTC().Truncate(time.Second)
		b.Deleted = &now
		return nil
	})
	return err
}

// Restore brings a deleted beacon back, unless its address has been saved again since.
func (s *Store) Restore(id string) (Beacon, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(b Beacon) bool { return b.ID == id && b.Deleted != nil })
	if i < 0 {
		return Beacon{}, ErrNotFound
	}
	if b, ok := s.byURL(s.list[i].URL); ok {
		return b, ErrExists
	}
	list := slices.Clone(s.list)
	list[i].Deleted = nil
	return list[i], s.write(list)
}

func (s *Store) change(id string, f func(*Beacon) error) (Beacon, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(b Beacon) bool { return b.ID == id && b.Deleted == nil })
	if i < 0 {
		return Beacon{}, ErrNotFound
	}
	list := slices.Clone(s.list)
	if err := f(&list[i]); err != nil {
		return s.list[i], err
	}
	return list[i], s.write(list)
}

// Empty removes for good what was deleted more than a month ago, and says how many that was.
func (s *Store) Empty() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.now().Add(-keep)
	list := slices.DeleteFunc(slices.Clone(s.list), func(b Beacon) bool { return b.Deleted != nil && b.Deleted.Before(before) })
	n := len(s.list) - len(list)
	if n == 0 {
		return 0, nil
	}
	return n, s.write(list)
}

// Purge removes every beacon for good.
func (s *Store) Purge() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(nil)
}

// Export is the beacons as Import takes them, without the deleted ones.
func (s *Store) Export() ([]byte, error) {
	return json.MarshalIndent(s.List(), "", "  ")
}

// Import adds the beacons in an exported file whose addresses aren't here yet, and changes none that are. It adds all of
// them or, when one isn't right, none.
func (s *Store) Import(file []byte) (added, same int, err error) {
	var in []Beacon
	if err := json.Unmarshal(file, &in); err != nil {
		return 0, 0, ErrFile
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, have := slices.Clone(s.list), map[string]bool{}
	for _, b := range s.list {
		if b.Deleted == nil {
			have[b.URL] = true
		}
	}
	for _, b := range in {
		addr, err := address(b.URL)
		if err != nil {
			return 0, 0, fmt.Errorf("%w: %q isn't an address that can be saved", ErrFile, short(b.URL, 80))
		}
		if have[addr] {
			same++
			continue
		}
		note := tidyNote(b.Note)
		if utf8.RuneCountInString(note) > MaxNote {
			return 0, 0, ErrNote
		}
		if b.Created.IsZero() {
			b.Created = s.now()
		}
		have[addr] = true
		list = append(list, Beacon{ID: newID(), URL: addr, Title: clean(b.Title, maxTitle), Description: clean(b.Description, maxDescription), Note: note, Created: b.Created.UTC().Truncate(time.Second)})
		added++
	}
	if len(list) > Max {
		return 0, 0, ErrFull
	}
	if added == 0 {
		return 0, same, nil
	}
	slices.SortStableFunc(list, func(a, b Beacon) int { return b.Created.Compare(a.Created) })
	return added, same, s.write(list)
}

// write puts the list in a file beside the real one, waits for the disk to have it and renames it over, so that a crash
// leaves the old list or the new. The list in memory changes only once the file has.
func (s *Store) write(list []Beacon) error {
	if list == nil {
		list = []Beacon{}
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("beacons: %w", err)
	}
	f, err := os.CreateTemp(s.dir, ".save-*")
	if err != nil {
		return fmt.Errorf("beacons: %w", err)
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), s.path())
	}
	if err != nil {
		return fmt.Errorf("beacons: %w", errors.Join(err, os.Remove(f.Name())))
	}
	s.list = list
	d, err := os.Open(s.dir) // makes the rename last through a power cut
	if err != nil {
		return fmt.Errorf("beacons: %w", err)
	}
	if err := errors.Join(d.Sync(), d.Close()); err != nil {
		return fmt.Errorf("beacons: %w", err)
	}
	return nil
}

var (
	link   = regexp.MustCompile(`(?i)https?://[^\s<>"]+`)
	domain = regexp.MustCompile(`^(?i)[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}(:[0-9]+)?([/?#]\S*)?$`)
)

// Parse finds the address in what was typed, pasted or shared, and gives the rest as the note. The scheme can be left
// off an address that comes first.
func Parse(text string) (addr, note string, err error) {
	text = strings.ToValidUTF8(strings.TrimSpace(text), "\uFFFD")
	raw, rest := "", ""
	if at := link.FindStringIndex(text); at != nil {
		raw = text[at[0]:at[1]]
		// the end of a sentence isn't the end of an address
		trimmed := strings.TrimRight(raw, ".,;:!?'")
		if strings.HasSuffix(trimmed, ")") && !strings.Contains(trimmed, "(") {
			trimmed = strings.TrimSuffix(trimmed, ")")
		}
		raw = trimmed
		rest = strings.TrimSpace(text[:at[0]]) + "\n" + strings.TrimSpace(text[at[1]:])
	} else if first := strings.Fields(text); len(first) > 0 && domain.MatchString(first[0]) {
		raw, rest = "https://"+first[0], strings.TrimPrefix(text, first[0])
	} else {
		return "", "", ErrNoURL
	}
	if addr, err = address(raw); err != nil {
		return "", "", err
	}
	if note = tidyNote(rest); utf8.RuneCountInString(note) > MaxNote {
		return "", "", ErrNote
	}
	return addr, note, nil
}

// address checks raw and takes off the parts that only track who followed a link, so that one page is one beacon.
func address(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxURL || u.Hostname() == "" || u.User != nil {
		return "", ErrURL
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", ErrURL
	}
	if u.Path == "" {
		u.Path = "/"
	}
	if u.RawQuery != "" {
		kept := slices.DeleteFunc(strings.Split(u.RawQuery, "&"), func(p string) bool {
			k, _, _ := strings.Cut(strings.ToLower(p), "=")
			return strings.HasPrefix(k, "utm_") || k == "fbclid" || k == "gclid"
		})
		u.RawQuery = strings.Join(kept, "&")
	}
	return u.String(), nil
}

func tidyNote(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\r\n", "\n"))
}

// clean makes a title or description one line of at most n characters.
func clean(s string, n int) string {
	return short(strings.Join(strings.Fields(strings.ToValidUTF8(s, "\uFFFD")), " "), n)
}

func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails: crypto/rand stops the program instead
	return hex.EncodeToString(b)
}
