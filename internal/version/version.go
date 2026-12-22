// Package version carries the build's release and commit, stamped in by the linker.
package version

// Info is what /version, the footer and `binnacle version` report.
type Info struct {
	Release string `json:"release"`
	Commit  string `json:"commit"`
}

func (i Info) String() string {
	return i.Release + " (" + i.Commit + ")"
}
