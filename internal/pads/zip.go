package pads

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"
)

// MaxZip is the most an import can be: every pad there can be, full and not compressed, with room for the zip's own lists.
const MaxZip = MaxPads*MaxSize + 64<<10

// maxEntries is how many files a zip may list. An export has at most MaxPads; the rest is room for a folder zipped by hand.
const maxEntries = 1000

// ErrZip means that a file can't be imported. What it says is for the person who chose the file.
var ErrZip = errors.New("the file can't be imported")

// WriteZip writes the pads as a zip with a markdown file for each.
func WriteZip(w io.Writer, list []Pad) error {
	z := zip.NewWriter(w)
	for _, p := range list {
		f, err := z.CreateHeader(&zip.FileHeader{Name: p.Name + ".md", Method: zip.Deflate, Modified: p.Modified})
		if err != nil {
			return fmt.Errorf("pads: %w", err)
		}
		if _, err := io.WriteString(f, p.Text); err != nil {
			return fmt.Errorf("pads: %w", err)
		}
	}
	if err := z.Close(); err != nil {
		return fmt.Errorf("pads: %w", err)
	}
	return nil
}

// ReadZip reads the markdown files in a zip as pads, in any folder, and passes over everything else. Each one's size is
// counted as it is unpacked, because what a zip says about itself can be wrong.
func ReadZip(b []byte) ([]Pad, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, fmt.Errorf("%w: it isn't a zip", ErrZip)
	}
	if len(z.File) > maxEntries {
		return nil, fmt.Errorf("%w: it holds more than %d files", ErrZip, maxEntries)
	}
	var out []Pad
	for _, f := range z.File {
		file := path.Base(strings.ReplaceAll(f.Name, `\`, "/"))
		name, ok := strings.CutSuffix(file, ".md")
		// a Mac's zip has a hidden "._name.md" beside each file
		if !ok || !f.Mode().IsRegular() || strings.HasPrefix(file, ".") {
			continue
		}
		if len(out) == MaxPads {
			return nil, fmt.Errorf("%w: it holds more than %d pads", ErrZip, MaxPads)
		}
		if !validName.MatchString(name) {
			return nil, fmt.Errorf("%w: %q isn't a pad's name, which is 1 to 40 lower-case letters, digits and dashes", ErrZip, short(name))
		}
		text, err := unpack(f)
		if err != nil {
			return nil, fmt.Errorf("%w: %s.md %w", ErrZip, name, err)
		}
		out = append(out, Pad{Name: name, Text: text})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: it has no pads in it, which are files ending in .md", ErrZip)
	}
	return out, nil
}

func unpack(f *zip.File) (string, error) {
	r, err := f.Open()
	if err != nil {
		return "", errors.New("is damaged or has a password")
	}
	b, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	_ = r.Close()
	switch {
	case err != nil:
		return "", errors.New("is damaged or has a password")
	case len(b) > MaxSize:
		return "", fmt.Errorf("is over %d KB, the most a pad holds", MaxSize>>10)
	case !utf8.Valid(b):
		return "", errors.New("isn't plain text")
	}
	return string(b), nil
}

func short(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return s
}
