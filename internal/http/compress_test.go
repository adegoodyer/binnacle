package http

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func getAs(h http.Handler, method, path string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func unzip(t *testing.T, b []byte) []byte {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPagesAndScriptsAreCompressed(t *testing.T) {
	s, _ := newServer(t)
	// a file server sets Content-Length, which the pages don't
	files := s.headers(compress(staticFiles(fstest.MapFS{"dist/app.js": {Data: bytes.Repeat([]byte("let a = 1;\n"), 500)}})))
	for _, path := range []string{"/", "/settings", "/no-such-page", "/static/dist/app.js"} {
		h := s.Handler()
		if strings.HasPrefix(path, "/static/") {
			h = files
		}
		plain := getAs(h, "GET", path)
		small := getAs(h, "GET", path, "Accept-Encoding", "gzip, deflate, br")
		if plain.Header().Get("Content-Encoding") != "" || small.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: encodings %q and %q", path, plain.Header().Get("Content-Encoding"), small.Header().Get("Content-Encoding"))
			continue
		}
		if small.Code != plain.Code || small.Header().Get("Content-Type") != plain.Header().Get("Content-Type") {
			t.Errorf("%s: compressed is %d %q, plain is %d %q", path, small.Code, small.Header().Get("Content-Type"), plain.Code, plain.Header().Get("Content-Type"))
		}
		if small.Header().Get("Vary") != "Accept-Encoding" || plain.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("%s: Vary is missing, so a cache could mix the two up", path)
		}
		if small.Header().Get("Content-Length") != "" {
			t.Errorf("%s: a compressed answer kept the plain length", path)
		}
		if small.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: a compressed answer lost the security headers", path)
		}
		if got := unzip(t, small.Body.Bytes()); !bytes.Equal(got, plain.Body.Bytes()) {
			t.Errorf("%s: unzips to %d bytes, want the %d of the plain answer", path, len(got), plain.Body.Len())
		}
	}
}

func TestWhatIsLeftUncompressed(t *testing.T) {
	big := strings.Repeat("binnacle ", 1000)
	serve := func(contentType, body string, status int) http.Handler {
		return compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if contentType != "" {
				w.Header().Set("Content-Type", contentType)
			}
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}))
	}
	for name, c := range map[string]struct {
		h       http.Handler
		headers []string
		want    string
	}{
		"text":             {serve("text/html; charset=utf-8", big, 200), []string{"Accept-Encoding", "gzip"}, "gzip"},
		"a guessed type":   {serve("", big, 200), []string{"Accept-Encoding", "gzip"}, "gzip"},
		"any encoding":     {serve("text/css", big, 200), []string{"Accept-Encoding", "*"}, "gzip"},
		"gzip refused":     {serve("text/css", big, 200), []string{"Accept-Encoding", "*, gzip;q=0"}, ""},
		"only brotli":      {serve("text/css", big, 200), []string{"Accept-Encoding", "br"}, ""},
		"a small answer":   {serve("text/css", "small", 200), []string{"Accept-Encoding", "gzip"}, ""},
		"a font":           {serve("font/woff2", big, 200), []string{"Accept-Encoding", "gzip"}, ""},
		"a PNG":            {serve("image/png", big, 200), []string{"Accept-Encoding", "gzip"}, ""},
		"part of a file":   {serve("text/css", big, 206), []string{"Accept-Encoding", "gzip", "Range", "bytes=0-8999"}, ""},
		"an error is kept": {serve("text/plain", "no", 503), []string{"Accept-Encoding", "gzip"}, ""},
	} {
		w := getAs(c.h, "GET", "/", c.headers...)
		if got := w.Header().Get("Content-Encoding"); got != c.want {
			t.Errorf("%s: Content-Encoding %q, want %q", name, got, c.want)
		}
		if c.want == "" && w.Body.Len() == 0 {
			t.Errorf("%s: the body was lost", name)
		}
	}
	if w := getAs(serve("text/plain", "no", 503), "GET", "/"); w.Code != 503 {
		t.Errorf("a small error became %d", w.Code)
	}
	empty := compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotModified) }))
	if w := getAs(empty, "GET", "/", "Accept-Encoding", "gzip"); w.Code != 304 || w.Body.Len() != 0 {
		t.Errorf("an unchanged file: %d with %d bytes", w.Code, w.Body.Len())
	}
}

// Written in small pieces, as templates and encoders do, the answer still comes out whole.
func TestCompressingPieces(t *testing.T) {
	h := compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for range 500 {
			_, _ = io.WriteString(w, "binnacle ")
		}
	}))
	w := getAs(h, "GET", "/", "Accept-Encoding", "gzip")
	if got := string(unzip(t, w.Body.Bytes())); got != strings.Repeat("binnacle ", 500) {
		t.Errorf("%d bytes came back", len(got))
	}
}

// Metrics compress themselves, and must not be compressed twice.
func TestMetricsAreCompressedOnce(t *testing.T) {
	s, _ := newServer(t)
	w := getAs(s.Handler(), "GET", "/metrics", "Accept-Encoding", "gzip")
	if w.Header().Get("Content-Encoding") != "gzip" || !bytes.Contains(unzip(t, w.Body.Bytes()), []byte("# HELP")) {
		t.Error("metrics don't unzip once to plain text")
	}
}
