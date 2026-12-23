//go:build race

package search

// raceSlowdown scales a timing budget: the race detector makes code several times slower.
const raceSlowdown = 10
