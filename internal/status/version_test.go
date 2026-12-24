package status

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

// a version is read from release or version, tidied, and refused when it isn't one
func TestVersion(t *testing.T) {
	answers := map[string]string{
		"/release": `{"release":"v0.6.0","commit":"58998208"}`,
		"/version": `{"version":"2026.12.1"}`,
		"/tag":     `{"release":"sha-fd0562f9"}`,
		"/full":    `{"release":"` + strings.Repeat("ab", 20) + `"}`,
		"/both":    `{"release":"","version":"1.2"}`,
		"/number":  `{"version":3}`,
		"/markup":  `{"version":"<b>1</b>"}`,
		"/long":    `{"version":"` + strings.Repeat("1", 60) + `"}`,
		"/html":    `<!doctype html>`,
		"/big":     `{"pad":"` + strings.Repeat("x", 8<<10) + `","version":"1"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/release", http.StatusFound)
			return
		}
		_, _ = fmt.Fprint(w, answers[r.URL.Path])
	}))
	defer srv.Close()
	c := newChecker()
	for path, want := range map[string]string{
		"/release": "v0.6.0", "/version": "2026.12.1", "/tag": "fd0562f9", "/full": "abababab", "/both": "1.2",
		"/number": "", "/markup": "", "/long": "", "/html": "", "/big": "", "/moved": "",
	} {
		c.readVersion(context.Background(), srv.URL+path, time.Second)
		if got := c.Version(srv.URL + path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	// a version that can't be read any more is forgotten, not shown as the running one
	answers["/release"] = "gone"
	c.readVersion(context.Background(), srv.URL+"/release", time.Second)
	if got := c.Version(srv.URL + "/release"); got != "" {
		t.Errorf("kept %q after a failure", got)
	}
	c.prune(nil, []string{srv.URL + "/version"})
	if c.Version(srv.URL+"/version") == "" || c.Version(srv.URL+"/tag") != "" {
		t.Error("prune keeps only the versions the config still has")
	}
}

func TestVersionTargets(t *testing.T) {
	d, probs := dashboard.Load("../dashboard/testdata/good/binnacle.yaml")
	if probs != nil {
		t.Fatal(probs)
	}
	got := strings.Join(VersionTargets(d), " ")
	if got != "http://web.ledger-dev.svc/version.json http://web.ledger-staging.svc/version.json http://web.ledger-prod.svc/version.json" {
		t.Errorf("version targets: %s", got)
	}
}
