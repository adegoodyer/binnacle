// Package status checks the dashboard's links and keeps the latest answer for each: a GET with no redirects
// followed, no cookies, a timeout (check.timeout, 3 s by default) and at most 4 KB of the body read, at most 8 at
// once. The first round runs at start-up; after that each round is spread across check.interval (30 s by default),
// so the checks don't all fire at once.
//
// What is checked comes from the config alone (dashboard.CheckTarget): an explicit check: or a link whose host
// matches check.hosts. Whether an answer is up depends on which: 2xx only for an explicit check:, 2xx or 3xx for a
// host match, because a login page's redirect still means the site answered.
package status

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

// The states a checked link is shown in. Checking is also what a link shows before its first answer.
const (
	Up       = "up"
	Down     = "down"
	Checking = "checking"
)

const (
	maxBody     = 4 << 10 // the most of a body read - only the status code matters
	concurrency = 8       // checks running at once
	spreadShare = 0.8     // the share of check.interval a round's starts are spread across
)

// Source is the dashboard being served - *live.Config.
type Source interface {
	Current() *dashboard.Dashboard
}

// Result is one check's answer.
type Result struct {
	Code int    // the HTTP status; 0 when there was no answer
	Err  string // why there was no answer: "timed out", "connection refused" ...
	At   time.Time
}

// Checker runs the checks and keeps each URL's latest result.
type Checker struct {
	src    Source
	log    *slog.Logger
	client *http.Client
	agent  string

	mu       sync.RWMutex
	results  map[string]Result
	versions map[dashboard.VersionSource]string // none while it can't be read

	checks   *prometheus.CounterVec
	duration prometheus.Histogram
	targets  prometheus.Gauge
}

// New makes a checker for the dashboards src serves. release goes in the User-Agent, so a site's logs show what the
// requests are.
func New(src Source, log *slog.Logger, release string) *Checker {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil // a check goes straight to the host the config names
	tr.MaxIdleConnsPerHost = 2
	return &Checker{
		src: src,
		log: log,
		client: &http.Client{
			Transport: tr,
			// a redirect is an answer: the 3xx itself is the result, and nothing is fetched from where it points
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			// no Jar, so a cookie a site sets is never stored or sent back
		},
		agent:   "binnacle/" + release + " (status check)",
		results: map[string]Result{}, versions: map[dashboard.VersionSource]string{},
		checks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "binnacle_status_checks_total", Help: "Status checks by result: the status class (2xx ... 5xx) or error.",
		}, []string{"result"}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "binnacle_status_check_duration_seconds", Help: "How long each status check took.",
			Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2, 3, 5},
		}),
		targets: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "binnacle_status_targets", Help: "URLs the status checks cover.",
		}),
	}
}

// Collectors are the checks' metrics.
func (c *Checker) Collectors() []prometheus.Collector {
	return []prometheus.Collector{c.checks, c.duration, c.targets}
}

// Check is url's state for the page. strict is whether only 2xx is up (an explicit check:). detail is the status
// code or why there was no answer, for the tooltip; at is when it was found, zero before the first check.
func (c *Checker) Check(url string, strict bool) (state, detail string, at time.Time) {
	c.mu.RLock()
	r, ok := c.results[url]
	c.mu.RUnlock()
	if !ok {
		return Checking, "", time.Time{}
	}
	return r.State(strict), r.Detail(), r.At
}

// State is up or down.
func (r Result) State(strict bool) string {
	if r.Err == "" && (r.Code >= 200 && r.Code < 300 || !strict && r.Code >= 300 && r.Code < 400) {
		return Up
	}
	return Down
}

// Detail is "HTTP 503" or the reason there was no answer.
func (r Result) Detail() string {
	if r.Err != "" {
		return r.Err
	}
	return "HTTP " + strconv.Itoa(r.Code)
}

// Targets is every URL the dashboard has checked, each once.
func Targets(d *dashboard.Dashboard) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range d.Entries() {
		envs := e.Envs
		if len(envs) == 0 {
			envs = []string{""}
		}
		for _, env := range envs {
			if t := d.CheckTarget(e, env); t != "" && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// Run checks until ctx ends: a first round straight away, then a round every check.interval with its checks spread
// across it. The settings and targets are read again each round, so a config change applies at the next.
func (c *Checker) Run(ctx context.Context) {
	first := true
	for {
		start := time.Now()
		d := c.src.Current()
		targets := Targets(d)
		c.targets.Set(float64(len(targets)))
		var spread time.Duration
		if !first {
			spread = time.Duration(float64(d.Check.Interval) * spreadShare)
		}
		versions := VersionTargets(d)
		jobs := c.checksOf(ctx, targets, d.Check.Timeout)
		for _, u := range versions {
			jobs = append(jobs, func() { c.readVersion(ctx, u, d.Check.Timeout) })
		}
		each(ctx, jobs, spread)
		c.prune(targets, versions)
		first = false
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(start.Add(d.Check.Interval))):
		}
	}
}

// Round checks each target once, at most concurrency at a time, their starts spread evenly across spread, and
// returns when they have all answered or timed out. A target that hangs holds up only itself.
func (c *Checker) Round(ctx context.Context, targets []string, timeout, spread time.Duration) {
	each(ctx, c.checksOf(ctx, targets, timeout), spread)
}

func (c *Checker) checksOf(ctx context.Context, targets []string, timeout time.Duration) []func() {
	jobs := make([]func(), 0, len(targets))
	for _, t := range targets {
		jobs = append(jobs, func() { c.record(t, c.check(ctx, t, timeout)) })
	}
	return jobs
}

// each runs the jobs, at most concurrency at a time, their starts spread evenly across spread.
func each(ctx context.Context, jobs []func(), spread time.Duration) {
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, job := range jobs {
		if spread > 0 && i > 0 {
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			case <-time.After(spread / time.Duration(len(jobs))):
			}
		}
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			job()
		}()
	}
	wg.Wait()
}

func (c *Checker) check(ctx context.Context, target string, timeout time.Duration) Result {
	start := time.Now()
	defer func() { c.duration.Observe(time.Since(start).Seconds()) }()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Result{Err: "not a URL", At: time.Now()}
	}
	req.Header.Set("User-Agent", c.agent)
	res, err := c.client.Do(req)
	if err != nil {
		return Result{Err: reason(err, timeout), At: time.Now()}
	}
	_, _ = io.CopyN(io.Discard, res.Body, maxBody)
	_ = res.Body.Close() // the rest is never read: closing drops the connection instead
	return Result{Code: res.StatusCode, At: time.Now()}
}

// reason is a short reason a check had no answer, for the tooltip.
func reason(err error, timeout time.Duration) string {
	var dns *net.DNSError
	var cert *x509.UnknownAuthorityError
	var host x509.HostnameError
	var ne net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout():
		return "timed out after " + timeout.String()
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &dns):
		return "no such host"
	case errors.As(err, &cert), errors.As(err, &host):
		return "certificate not trusted"
	}
	var ue *url.Error
	if errors.As(err, &ue) && errors.Is(ue.Err, io.EOF) {
		return "closed without answering"
	}
	return "unreachable"
}

func (c *Checker) record(target string, r Result) {
	class := "error"
	if r.Err == "" {
		class = strconv.Itoa(r.Code/100) + "xx"
	}
	c.checks.WithLabelValues(class).Inc()
	c.mu.Lock()
	prev, seen := c.results[target]
	c.results[target] = r
	c.mu.Unlock()
	// a change is logged by host only - the path can hold more than the logs need
	if seen && prev.Detail() != r.Detail() && (prev.Err != "" || r.Err != "" || prev.Code/100 != r.Code/100) {
		host := target
		if u, err := url.Parse(target); err == nil {
			host = u.Host
		}
		c.log.Info("status changed", "host", host, "from", prev.Detail(), "to", r.Detail())
	}
}

// prune forgets URLs the config no longer checks.
func (c *Checker) prune(targets []string, versions []dashboard.VersionSource) {
	keep := make(map[string]bool, len(targets))
	for _, t := range targets {
		keep[t] = true
	}
	c.mu.Lock()
	for t := range c.results {
		if !keep[t] {
			delete(c.results, t)
		}
	}
	for u := range c.versions {
		if !slices.Contains(versions, u) {
			delete(c.versions, u)
		}
	}
	c.mu.Unlock()
}
