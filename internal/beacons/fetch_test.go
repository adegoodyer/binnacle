package beacons

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// UAT N.19: nothing but the internet, on the web's own ports
func TestPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.215.14:443": true, "93.184.215.14:80": true, "[2606:4700::1111]:443": true,
		"93.184.215.14:22": false, "93.184.215.14:8080": false,
		"127.0.0.1:80": false, "10.96.0.1:443": false, "10.244.1.2:80": false, "172.16.0.1:80": false, "192.168.1.10:443": false,
		"169.254.169.254:80": false, "100.100.1.1:443": false, "0.0.0.0:80": false, "224.0.0.1:80": false, "255.255.255.255:80": false, "198.18.0.1:80": false,
		"[::1]:80": false, "[::ffff:10.0.0.1]:443": false, "[fd00::1]:443": false, "[fe80::1]:443": false, "[64:ff9b::a00:1]:443": false, "[2002:a00:1::]:443": false,
	} {
		if got := public(netip.MustParseAddrPort(addr)); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}

func TestFetchRefusesTheNetworkItIsIn(t *testing.T) {
	asked := false
	inside := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer inside.Close()
	if _, _, err := NewFetcher("test").Fetch(context.Background(), inside.URL); !errors.Is(err, errPrivate) || asked {
		t.Errorf("fetched from loopback: %v", err)
	}
	// a page that is allowed can't send the fetcher to one that isn't
	outside := httptest.NewServer(http.RedirectHandler(inside.URL, http.StatusFound))
	defer outside.Close()
	allowed := netip.MustParseAddrPort(strings.TrimPrefix(outside.URL, "http://"))
	f := newFetcher("test", func(ap netip.AddrPort) bool { return ap == allowed })
	if _, _, err := f.Fetch(context.Background(), outside.URL); !errors.Is(err, errPrivate) || asked {
		t.Errorf("followed a redirect inside: %v", err)
	}
}

func TestFetch(t *testing.T) {
	pages := map[string][3]string{ // the page, its title, its description
		"/plain":  {`<html><head><title> Plain &amp; simple </title><meta name="Description" content="About it"></head><body><svg><title>Icon</title></svg>`, "Plain & simple", "About it"},
		"/og":     {`<meta property="og:title" content="The article"><title>The article | Site</title><meta property="og:description" content="Shared"><meta name="description" content="Plain">`, "The article", "Shared"},
		"/twice":  {`<title>1.&amp;nbsp;Types &amp;amp; more</title>`, "1.\u00a0Types & more", ""},
		"/none":   {`<p>nothing`, "", ""},
		"/latin":  {"<meta charset=iso-8859-1><title>Caf\xe9</title>", "Café", ""},
		"/script": {`<title><script>alert(1)</script></title>`, "<script>alert(1)</script>", ""}, // text: the template escapes it
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.UserAgent(), "binnacle/test") || r.Header.Get("Cookie") != "" {
			t.Errorf("asked as %q", r.UserAgent())
		}
		switch p, ok := pages[r.URL.Path]; {
		case ok:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, p[0])
		case r.URL.Path == "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
		case r.URL.Path == "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := newFetcher("test", func(netip.AddrPort) bool { return true })
	for path, p := range pages {
		title, desc, err := f.Fetch(context.Background(), srv.URL+path)
		if err != nil || title != p[1] || desc != p[2] {
			t.Errorf("%s: %q, %q, %v", path, title, desc, err)
		}
	}
	for _, path := range []string{"/pdf", "/loop", "/missing"} {
		if title, _, err := f.Fetch(context.Background(), srv.URL+path); err == nil {
			t.Errorf("%s gave %q", path, title)
		}
	}
}
