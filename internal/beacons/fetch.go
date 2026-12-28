package beacons

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	fetchTime = 6 * time.Second
	fetchSize = 1 << 20 // of a page: the title and description are near its start
)

var errPrivate = errors.New("not an address on the internet")

// Fetcher reads what a page says about itself. It only ever connects to addresses on the internet: whoever can save a
// beacon must not be able to make the server reach into the network it runs in, by a name, an address or a redirect.
type Fetcher struct {
	client *http.Client
	agent  string
}

// NewFetcher makes a Fetcher. release goes in the User-Agent, so that a site's logs show what asked.
func NewFetcher(release string) *Fetcher { return newFetcher(release, public) }

func newFetcher(release string, allowed func(netip.AddrPort) bool) *Fetcher {
	d := &net.Dialer{
		Timeout: 3 * time.Second,
		// called with the address about to be connected to, after the name was looked up, so a name can't change between
		// the check and the connection
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !allowed(ap) {
				return errPrivate
			}
			return nil
		},
	}
	return &Fetcher{
		agent: "Mozilla/5.0 (compatible; binnacle/" + release + "; +https://github.com/adegoodyer/binnacle)",
		client: &http.Client{
			Timeout: fetchTime,
			// no Proxy: one from the environment would do the connecting, past the check
			Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 3 * time.Second, DisableKeepAlives: true, ForceAttemptHTTP2: true, MaxResponseHeaderBytes: 64 << 10},
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				return nil
			},
		},
	}
}

// ranges that Go doesn't count as private but that aren't the internet either
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier NAT, and Tailscale
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	// IPv6 addresses that carry an IPv4 one inside
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2001::/32"),
}

func public(ap netip.AddrPort) bool {
	a := ap.Addr().Unmap()
	if ap.Port() != 80 && ap.Port() != 443 || !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range special {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Fetch gives the title and description of the page at addr.
func (f *Fetcher) Fetch(ctx context.Context, addr string) (title, description string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", f.agent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "en-GB,en;q=0.8")
	res, err := f.client.Do(req) //nolint:gosec // only to the internet: see Control in newFetcher
	if err != nil {
		return "", "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if strings.HasPrefix(res.Request.URL.Hostname(), "consent.") {
		return "", "", errors.New("the site asks about cookies first")
	}
	kind := res.Header.Get("Content-Type")
	if mt, _, _ := mime.ParseMediaType(kind); mt != "text/html" && mt != "application/xhtml+xml" {
		return "", "", errors.New("not a web page")
	}
	body, err := charset.NewReader(io.LimitReader(res.Body, fetchSize), kind)
	if err != nil {
		return "", "", err
	}
	title, description = describe(body)
	// some sites escape them twice
	return html.UnescapeString(title), html.UnescapeString(description), nil
}

// describe reads a page's title and description, taking the ones made for sharing first: they leave out the site's name.
func describe(r io.Reader) (title, description string) {
	var plain, og, meta, ogMeta string
	z := html.NewTokenizer(r)
	for {
		switch z.Next() {
		case html.ErrorToken: // the end of the page, or of what is read of it
			return first(og, plain), first(ogMeta, meta)
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			switch t.Data {
			case "body":
				if og != "" || plain != "" {
					return first(og, plain), first(ogMeta, meta)
				}
			case "title":
				if plain == "" && z.Next() == html.TextToken {
					plain = strings.TrimSpace(z.Token().Data)
				}
			case "meta":
				a := map[string]string{}
				for _, at := range t.Attr {
					a[at.Key] = at.Val
				}
				v := strings.TrimSpace(a["content"])
				switch strings.ToLower(first(a["property"], a["name"])) {
				case "og:title":
					og = first(og, v)
				case "og:description":
					ogMeta = first(ogMeta, v)
				case "description":
					meta = first(meta, v)
				}
			}
		}
	}
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
