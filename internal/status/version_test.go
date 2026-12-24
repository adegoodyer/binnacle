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
		"/big":     `{"pad":"` + strings.Repeat("x", 80<<10) + `","version":"1"}`,
		"/status":  `{"pad":"` + strings.Repeat("x", 8<<10) + `","Version":"v3.6.7"}`,
		"/nested":  `{"status":"success","data":{"Version":"3.17.0"}}`,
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
	src := func(path, field string) dashboard.VersionSource {
		return dashboard.VersionSource{URL: srv.URL + path, Field: field}
	}
	for path, want := range map[string]string{
		"/release": "v0.6.0", "/version": "2026.12.1", "/tag": "fd0562f9", "/full": "abababab", "/both": "1.2",
		"/number": "", "/markup": "", "/long": "", "/html": "", "/big": "", "/moved": "", "/status": "v3.6.7", "/nested": "",
	} {
		c.readVersion(context.Background(), src(path, ""), time.Second)
		if got := c.Version(src(path, "")); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	// a field's path is followed into the answer, and nothing else is tried when it isn't there
	for field, want := range map[string]string{"data.version": "3.17.0", "DATA.Version": "3.17.0", "data": "", "data.version.x": "", "status.version": ""} {
		c.readVersion(context.Background(), src("/nested", field), time.Second)
		if got := c.Version(src("/nested", field)); got != want {
			t.Errorf("field %s: %q, want %q", field, got, want)
		}
	}
	// a version that can't be read any more is forgotten, not shown as the running one
	answers["/release"] = "gone"
	c.readVersion(context.Background(), src("/release", ""), time.Second)
	if got := c.Version(src("/release", "")); got != "" {
		t.Errorf("kept %q after a failure", got)
	}
	c.prune(nil, []dashboard.VersionSource{src("/version", "")})
	if c.Version(src("/version", "")) == "" || c.Version(src("/tag", "")) != "" {
		t.Error("prune keeps only the versions the config still has")
	}
}

func TestVersionTargets(t *testing.T) {
	d, probs := dashboard.Load("../dashboard/testdata/good/binnacle.yaml")
	if probs != nil {
		t.Fatal(probs)
	}
	var urls []string
	for _, src := range VersionTargets(d) {
		urls = append(urls, strings.TrimSpace(src.URL+" "+src.Field))
	}
	got := strings.Join(urls, " ")
	if got != "https://deploys.example.internal/api/version data.version http://web.ledger-dev.svc/version.json http://web.ledger-staging.svc/version.json http://web.ledger-prod.svc/version.json" {
		t.Errorf("version targets: %s", got)
	}
}
