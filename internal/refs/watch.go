package refs

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

const (
	swapEvery = 5 * time.Second // looking where the source's link points: one call for each source
	scanEvery = time.Minute     // looking at every file's size and time, for a folder that is edited in place
)

// Notes keeps the index in step with the folders the config names.
//
// It looks at them on a timer rather than asking the system for events. Events don't cover the folders inside a
// folder, some network and Docker mounts never send any, and git-sync's folder may not exist until its first clone.
type Notes struct {
	config interface{ Current() *dashboard.Dashboard }
	log    *slog.Logger
	cur    atomic.Pointer[Index]
	failed map[string]string // each source's last error, so that it is logged once

	files, indexed *prometheus.GaugeVec
}

// New has an empty index until Run.
func New(config interface{ Current() *dashboard.Dashboard }, log *slog.Logger) *Notes {
	n := &Notes{
		config: config, log: log, failed: map[string]string{},
		files: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "binnacle_refs_files", Help: "Notes indexed from each source; 0 when its folder can't be read.",
		}, []string{"source"}),
		indexed: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "binnacle_refs_indexed_timestamp_seconds", Help: "When each source was last indexed - when its notes last changed, not when they were last checked.",
		}, []string{"source"}),
	}
	n.cur.Store(&Index{})
	return n
}

// Current is the index to search.
func (n *Notes) Current() *Index { return n.cur.Load() }

// Collectors are the notes' metrics.
func (n *Notes) Collectors() []prometheus.Collector {
	return []prometheus.Collector{n.files, n.indexed}
}

// Run indexes the notes and keeps the index up to date until ctx ends.
func (n *Notes) Run(ctx context.Context) {
	n.refresh(true)
	t := time.NewTicker(swapEvery)
	defer t.Stop()
	scanned := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			scan := time.Since(scanned) >= scanEvery
			if scan {
				scanned = time.Now()
			}
			n.refresh(scan)
		}
	}
}

// refresh indexes again the sources that changed. A source that can't be read keeps the notes it had.
func (n *Notes) refresh(scan bool) {
	old := n.Current()
	next := &Index{}
	changed := false
	for _, rs := range n.config.Current().Refs {
		var was *Source
		if i := slices.IndexFunc(old.Sources, func(s *Source) bool { return s.Name == rs.Name }); i >= 0 {
			was = old.Sources[i]
		}
		if was != nil && was.RefSource == rs && !n.moved(was, scan) {
			next.Sources = append(next.Sources, was)
			continue
		}
		start := time.Now()
		s, err := Read(rs)
		if err != nil {
			if n.failed[rs.Name] != err.Error() {
				n.failed[rs.Name] = err.Error()
				n.log.Warn("notes not read", "source", rs.Name, "error", err.Error(), "keeping", was != nil)
			}
			if was != nil {
				next.Sources = append(next.Sources, was)
			} else {
				n.files.WithLabelValues(rs.Name).Set(0)
			}
			continue
		}
		delete(n.failed, rs.Name)
		next.Sources = append(next.Sources, s)
		changed = true
		n.files.WithLabelValues(rs.Name).Set(float64(len(s.Files)))
		n.indexed.WithLabelValues(rs.Name).Set(float64(s.IndexedAt.Unix()))
		n.log.Info("notes indexed", "source", rs.Name, "files", len(s.Files), "skipped", s.Skipped, "commit", s.Commit, "ms", time.Since(start).Milliseconds())
	}
	for _, s := range old.Sources { // a source taken out of the config
		if !slices.ContainsFunc(next.Sources, func(x *Source) bool { return x.Name == s.Name }) {
			changed = true
			n.files.DeleteLabelValues(s.Name)
			n.indexed.DeleteLabelValues(s.Name)
			delete(n.failed, s.Name)
		}
	}
	if changed {
		n.cur.Store(next)
	}
}

// moved is whether the source's folder now holds something else: a link pointing elsewhere or, when scan is set, any
// file added, removed or edited. A folder that is missing counts as moved, so that Read says why.
func (n *Notes) moved(s *Source, scan bool) bool {
	root, err := filepath.EvalSymlinks(s.Path)
	if err != nil || root != s.Root {
		return true
	}
	if !scan {
		return false
	}
	_, print, err := list(root)
	return err != nil || print != s.print
}
