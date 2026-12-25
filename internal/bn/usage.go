package bn

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/adegoodyer/binnacle/internal/search"
)

// maxKept is the most results a usage file remembers; the ones used longest ago go first.
const maxKept = 500

// used is one result's record, the same as the browser keeps: the total, the decayed count and when it was last opened.
type used struct {
	Count int       `json:"count"`
	Score float64   `json:"score"`
	Last  time.Time `json:"last"`
}

// readUsage reads the usage file. One that is missing or damaged is an empty history: it only affects the order.
func readUsage(path string) map[string]used {
	out := map[string]used{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	if json.Unmarshal(b, &out) != nil || out == nil {
		return map[string]used{}
	}
	return out
}

func forSearch(m map[string]used) map[string]search.Usage {
	out := make(map[string]search.Usage, len(m))
	for rid, u := range m {
		out[rid] = search.Usage{Score: u.Score, Last: u.Last}
	}
	return out
}

// recordUse adds one more open of rid. The file is read again first, so two terminals don't undo each other's, and is
// replaced whole.
func recordUse(path, rid string, now time.Time) error {
	m := readUsage(path)
	u := m[rid]
	next := search.Usage{Score: u.Score, Last: u.Last}.Open(now)
	m[rid] = used{Count: u.Count + 1, Score: next.Score, Last: next.Last}
	if len(m) > maxKept {
		ids := make([]string, 0, len(m))
		for id := range m {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return m[ids[i]].Last.After(m[ids[j]].Last) })
		for _, id := range ids[maxKept:] {
			delete(m, id)
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".usage-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		if rm := os.Remove(tmp.Name()); rm != nil && !errors.Is(rm, fs.ErrNotExist) {
			err = errors.Join(err, rm)
		}
	}
	return err
}
