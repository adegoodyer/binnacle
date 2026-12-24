package status

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

type fixed struct{ d *dashboard.Dashboard }

func (f fixed) Current() *dashboard.Dashboard { return f.d }

func newChecker() *Checker {
	return New(fixed{&dashboard.Dashboard{}}, slog.New(slog.NewTextHandler(io.Discard, nil)), "v0.0.0-test")
}

// counting wraps each response body, so a test can see how much of it the checker read
type counting struct {
	next http.RoundTripper
	read *atomic.Int64
}

func (c counting) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := c.next.RoundTrip(r)
	if res != nil && r.URL.Path == "/big" {
		res.Body = countBody{res.Body, c.read}
	}
	return res, err
}

type countBody struct {
	io.ReadCloser
	n *atomic.Int64
}

func (b countBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n.Add(int64(n))
	return n, err
}

// UAT 1.12: a host match is up on 2xx or 3xx, an explicit check: only on 2xx; no answer is down
func TestResultState(t *testing.T) {
	for _, tc := range []struct {
		r             Result
		loose, strict string
	}{
		{Result{Code: 200}, Up, Up},
		{Result{Code: 204}, Up, Up},
		{Result{Code: 302}, Up, Down},
		{Result{Code: 404}, Down, Down},
		{Result{Code: 503}, Down, Down},
		{Result{Err: "timed out after 3s"}, Down, Down},
	} {
		if got := tc.r.State(false); got != tc.loose {
			t.Errorf("%+v host match: %s, want %s", tc.r, got, tc.loose)
		}
		if got := tc.r.State(true); got != tc.strict {
			t.Errorf("%+v explicit: %s, want %s", tc.r, got, tc.strict)
		}
	}
	if (Result{Code: 503}).Detail() != "HTTP 503" || (Result{Err: "connection refused"}).Detail() != "connection refused" {
		t.Error("Detail")
	}
	c := newChecker()
	if st, d, at := c.Check("https://never.example.internal", false); st != Checking || d != "" || !at.IsZero() {
		t.Errorf("before its first check: %s %q %v", st, d, at)
	}
}

// UAT 1.14, N.5, N.6: no redirect followed, no cookie sent back, at most 4 KB read; a host that never answers is
// down after the timeout and holds up nothing else
func TestRound(t *testing.T) {
	var followed, cookies, agentOK atomic.Int64
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.UserAgent(), "binnacle/v0.0.0-test") {
			agentOK.Add(1)
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "x"})
		if r.Header.Get("Cookie") != "" {
			cookies.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/landing", http.StatusFound) })
	mux.HandleFunc("/landing", func(w http.ResponseWriter, _ *http.Request) { followed.Add(1) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) {
		chunk := make([]byte, 64<<10)
		for i := 0; i < 160; i++ { // 10 MB, if anyone reads it
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	mux.HandleFunc("/hang", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer close(release)

	refused := "http://127.0.0.1:1/" // nothing listens on port 1, and no outgoing connection is ever given it

	c := newChecker()
	var read atomic.Int64
	c.client.Transport = counting{c.client.Transport, &read}
	targets := []string{srv.URL + "/hang", srv.URL + "/ok", srv.URL + "/redirect", srv.URL + "/big", srv.URL + "/down", refused}
	start := time.Now()
	c.Round(context.Background(), targets, 300*time.Millisecond, 0)
	c.Round(context.Background(), []string{srv.URL + "/ok"}, time.Second, 0) // a second visit, to see if the cookie comes back
	took := time.Since(start)

	want := map[string]string{
		"/hang": "timed out after 300ms", "/ok": "HTTP 200", "/redirect": "HTTP 302", "/big": "HTTP 200", "/down": "HTTP 503",
	}
	for path, detail := range want {
		if _, d, _ := c.Check(srv.URL+path, false); d != detail {
			t.Errorf("%s: %q, want %q", path, d, detail)
		}
	}
	if st, d, _ := c.Check(refused, false); st != Down || d != "connection refused" {
		t.Errorf("a closed port: %s %q", st, d)
	}
	if followed.Load() != 0 {
		t.Error("a redirect was followed")
	}
	if cookies.Load() != 0 {
		t.Error("a cookie was sent back")
	}
	if agentOK.Load() != 2 {
		t.Errorf("User-Agent: %d of 2 requests said binnacle", agentOK.Load())
	}
	if n := read.Load(); n > maxBody {
		t.Errorf("read %d bytes of the 10 MB body, more than %d", n, maxBody)
	}
	if took > 2*time.Second {
		t.Errorf("the rounds took %v - the hanging host held them up", took)
	}
	// the hanging host took its 300 ms, but the others had answered before it did
	_, _, hungAt := c.Check(srv.URL+"/hang", false)
	_, _, okAt := c.Check(srv.URL+"/down", false)
	if !okAt.Before(hungAt) {
		t.Errorf("the other checks waited for the hanging host: down at %v, hang at %v", okAt, hungAt)
	}
}

// each round's starts are spread out, and a URL the config dropped is forgotten
func TestSpreadAndPrune(t *testing.T) {
	var hits []time.Time
	var mu = make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu <- struct{}{}
		hits = append(hits, time.Now())
		<-mu
	}))
	defer srv.Close()
	c := newChecker()
	c.Round(context.Background(), []string{srv.URL + "/a", srv.URL + "/b", srv.URL + "/c", srv.URL + "/d"}, time.Second, 400*time.Millisecond)
	if len(hits) != 4 || hits[3].Sub(hits[0]) < 250*time.Millisecond {
		t.Errorf("the starts weren't spread across the round: %v", hits)
	}
	c.prune([]string{srv.URL + "/a"}, nil)
	if st, _, _ := c.Check(srv.URL+"/b", false); st != Checking {
		t.Errorf("a dropped URL is forgotten, got %s", st)
	}
	if st, _, _ := c.Check(srv.URL+"/a", false); st != Up {
		t.Errorf("a kept URL keeps its result, got %s", st)
	}
}

// Targets lists each checked URL once, from the config alone
func TestTargets(t *testing.T) {
	d, probs := dashboard.Load("../dashboard/testdata/good/binnacle.yaml")
	if probs != nil {
		t.Fatal(probs)
	}
	got := strings.Join(Targets(d), " ")
	want := "https://deploys.example.internal https://pantry.example.internal http://web.ledger-dev.svc/healthz http://web.ledger-staging.svc/healthz http://web.ledger-prod.svc/healthz"
	if got != want {
		t.Errorf("Targets:\n got %s\nwant %s", got, want)
	}
}

// UAT X.3: a check's or a version's address can carry a key in its path, query or sign-in part - only its host is logged,
// whatever the answer
func TestLogsHoldOnlyTheHost(t *testing.T) {
	const private = "zz-private"
	var logs bytes.Buffer
	c := New(fixed{&dashboard.Dashboard{}}, slog.New(slog.NewJSONHandler(&logs, nil)), "v0.0.0-test")
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
	target := strings.Replace(srv.URL, "http://", "http://me:"+private+"@", 1) + "/" + private + "?key=" + private
	round := func() {
		c.Round(context.Background(), []string{target}, time.Second, 0)
		c.readVersion(context.Background(), dashboard.VersionSource{URL: target}, time.Second)
	}
	round()
	code = http.StatusInternalServerError
	round()
	srv.Close()
	round()
	out := logs.String()
	if strings.Count(out, "status changed") != 2 || !strings.Contains(out, strings.TrimPrefix(srv.URL, "http://")) {
		t.Errorf("want two changes logged with the host: %s", out)
	}
	if strings.Contains(out, private) {
		t.Errorf("the log holds part of the address: %s", out)
	}
}
