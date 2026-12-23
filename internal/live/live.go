// Package live holds the dashboard the server shows and keeps it in step with the config files: it watches their
// folders and swaps in a new dashboard only when the files load cleanly. A config that stops loading keeps the last
// good dashboard, and the problems are kept for the page's banner and the metrics.
//
// It watches folders, not files: a Kubernetes ConfigMap mounted as a folder updates by swapping a symlink, which a
// watch on the file itself never sees (and a subPath mount never updates at all).
package live

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

// settle is how long Watch waits after the last change before reloading - one save, or one ConfigMap update, is a
// burst of events.
const settle = 300 * time.Millisecond

// Config is the dashboard being served and what happened to the config since.
type Config struct {
	path string
	log  *slog.Logger
	cur  atomic.Pointer[dashboard.Dashboard]

	mu       sync.Mutex
	loadedAt time.Time          // when cur was loaded
	problems dashboard.Problems // why the last reload failed; nil when it worked
	failedAt time.Time

	valid   prometheus.Gauge
	reloads *prometheus.CounterVec
	entries prometheus.Gauge
}

// Status is what the page and /readyz need to know.
type Status struct {
	LoadedAt time.Time          // when the dashboard being served was loaded
	Problems dashboard.Problems // the last reload's problems - the dashboard served is the last good one
	FailedAt time.Time
}

// Open loads the config at path. It fails, with every problem, when the config doesn't load - there is no last good
// dashboard to fall back on yet.
func Open(path string, log *slog.Logger) (*Config, error) {
	c := &Config{
		path: path,
		log:  log,
		valid: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "binnacle_config_valid", Help: "1 when the config files load cleanly, 0 when the last reload failed and the last good dashboard is shown.",
		}),
		reloads: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "binnacle_config_reloads_total", Help: "Config reloads after a change, by result.",
		}, []string{"result"}),
		entries: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "binnacle_entries", Help: "Entries in the dashboard being served - a sudden drop means an include went missing.",
		}),
	}
	d, probs := dashboard.Load(path)
	if probs != nil {
		return nil, probs
	}
	c.set(d)
	return c, nil
}

// Current is the dashboard to show.
func (c *Config) Current() *dashboard.Dashboard { return c.cur.Load() }

// Status says when the dashboard was loaded and whether the latest reload failed.
func (c *Config) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Status{LoadedAt: c.loadedAt, Problems: c.problems, FailedAt: c.failedAt}
}

// Collectors are the config's metrics.
func (c *Config) Collectors() []prometheus.Collector {
	return []prometheus.Collector{c.valid, c.reloads, c.entries}
}

func (c *Config) set(d *dashboard.Dashboard) {
	c.cur.Store(d)
	c.mu.Lock()
	c.loadedAt, c.problems, c.failedAt = time.Now(), nil, time.Time{}
	c.mu.Unlock()
	c.valid.Set(1)
	c.entries.Set(float64(len(d.Entries())))
}

// Reload loads the config again and swaps it in when it loads cleanly; otherwise the dashboard stays as it was and
// the problems are kept. It reports whether the new config was taken.
func (c *Config) Reload() bool {
	d, probs := dashboard.Load(c.path)
	if probs != nil {
		c.mu.Lock()
		c.problems, c.failedAt = probs, time.Now()
		c.mu.Unlock()
		c.valid.Set(0)
		c.reloads.WithLabelValues("invalid").Inc()
		first := probs[0].String()
		c.log.Warn("config not loaded - keeping the last good one", "problems", len(probs), "first", first)
		return false
	}
	c.set(d)
	c.reloads.WithLabelValues("ok").Inc()
	c.log.Info("config loaded", "groups", len(d.Groups), "entries", len(d.Entries()), "files", len(d.Files))
	return true
}

// Watch reloads the config whenever something changes in the folders of its files, until ctx ends. The folders are
// looked at again after each reload, so a new include is watched too.
func (c *Config) Watch(ctx context.Context) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer func() { _ = w.Close() }()
	watched := map[string]bool{}
	watch := func() {
		for _, f := range c.files() {
			dir := filepath.Dir(f)
			if watched[dir] {
				continue
			}
			if err := w.Add(dir); err != nil {
				c.log.Warn("can't watch a config folder", "dir", dir, "error", err.Error())
				continue
			}
			watched[dir] = true
		}
	}
	watch()

	var timer *time.Timer
	fire := make(chan struct{}, 1)
	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-w.Events:
			if !ok {
				return nil
			}
			if !c.mine(e.Name) {
				continue
			}
			// many events per change: reload once they stop
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(settle, func() {
				select {
				case fire <- struct{}{}:
				default:
				}
			})
		case err, ok := <-w.Errors:
			if !ok {
				return nil
			}
			c.log.Warn("config watch", "error", err.Error())
		case <-fire:
			c.Reload()
			watch()
		}
	}
}

// mine is whether a change to name concerns the config: one of its files, or a ConfigMap's ..data symlink, which a
// mounted ConfigMap swaps to update every file at once. Anything else in the folders - a log, an editor's swap file -
// is not a reason to reload.
func (c *Config) mine(name string) bool {
	if filepath.Base(name) == "..data" {
		return true
	}
	name = filepath.Clean(name)
	for _, f := range c.files() {
		if filepath.Clean(f) == name {
			return true
		}
	}
	return false
}

// files are the config's files: the main one and the includes of the dashboard being served.
func (c *Config) files() []string {
	files := []string{c.path}
	if d := c.Current(); d != nil {
		files = append(files, d.Files...)
	}
	return files
}
