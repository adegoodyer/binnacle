package http

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// minCompress is the smallest answer worth compressing: below it, gzip saves less than a network packet.
const minCompress = 1024

var gzipWriters = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}

// compress gzips text answers for clients that accept it, so binnacle is as quick without a proxy that does it.
// Images and fonts are compressed already, and /metrics compresses itself.
func compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := &compressor{ResponseWriter: w, accepts: r.Method != http.MethodHead && r.Header.Get("Range") == "" && acceptsGzip(r.Header)}
		next.ServeHTTP(c, r)
		c.close() // not deferred: after a panic, net/http must cut the answer short, not finish it neatly
	})
}

// acceptsGzip reads Accept-Encoding: gzip by name, or else by "*", unless its q is 0.
func acceptsGzip(h http.Header) bool {
	star := false
	for _, part := range strings.Split(strings.Join(h.Values("Accept-Encoding"), ","), ",") {
		name, params, _ := strings.Cut(part, ";")
		ok := true
		if k, v, found := strings.Cut(params, "="); found && strings.EqualFold(strings.TrimSpace(k), "q") {
			q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			ok = err == nil && q > 0
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "gzip":
			return ok
		case "*":
			star = ok
		}
	}
	return star
}

func compressible(contentType string) bool {
	t, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch t {
	case "application/json", "application/javascript", "application/manifest+json", "image/svg+xml":
		return true
	}
	return strings.HasPrefix(t, "text/")
}

// compressor holds back the start of an answer until there is enough of it to know whether to compress it.
type compressor struct {
	http.ResponseWriter
	accepts bool
	status  int
	held    []byte
	decided bool
	gz      *gzip.Writer
}

func (c *compressor) WriteHeader(code int) {
	if code >= 100 && code < 200 { // an early hint, not the answer
		c.ResponseWriter.WriteHeader(code)
		return
	}
	if c.status == 0 {
		c.status = code
	}
}

func (c *compressor) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if !c.decided {
		if len(c.held)+len(b) < minCompress {
			c.held = append(c.held, b...)
			return len(b), nil
		}
		if err := c.decide(b, true); err != nil {
			return 0, err
		}
	}
	return c.write(b)
}

func (c *compressor) write(b []byte) (int, error) {
	if c.gz != nil {
		return c.gz.Write(b)
	}
	return c.ResponseWriter.Write(b)
}

// decide sends the headers, compressed or not, then whatever was held. next is the part about to be written, which
// the type is guessed from when nothing was held.
func (c *compressor) decide(next []byte, big bool) error {
	c.decided = true
	h := c.Header()
	if h.Get("Content-Type") == "" && len(c.held)+len(next) > 0 {
		// net/http would guess from the first bytes it is given, which may be compressed ones
		h.Set("Content-Type", http.DetectContentType(append(c.held[:len(c.held):len(c.held)], next...)))
	}
	if h.Get("Content-Encoding") == "" && compressible(h.Get("Content-Type")) {
		h.Add("Vary", "Accept-Encoding") // on the plain answer too, or a cache could give either to anyone
		if big && c.accepts && c.status != http.StatusPartialContent {
			h.Set("Content-Encoding", "gzip")
			h.Del("Content-Length")
			h.Del("Accept-Ranges")
			c.gz = gzipWriters.Get().(*gzip.Writer)
			c.gz.Reset(c.ResponseWriter)
		}
	}
	c.ResponseWriter.WriteHeader(c.status)
	if len(c.held) == 0 {
		return nil
	}
	_, err := c.write(c.held)
	c.held = nil
	return err
}

func (c *compressor) close() {
	if !c.decided && c.status != 0 {
		_ = c.decide(nil, false)
	}
	if c.gz != nil {
		_ = c.gz.Close()
		c.gz.Reset(io.Discard)
		gzipWriters.Put(c.gz)
		c.gz = nil
	}
}
