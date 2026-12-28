// Package config reads binnacle's settings from the environment and refuses to start on a bad one. The dashboard
// itself (links, groups, refs) is a YAML file, not settings - it arrives with BINNACLE_CONFIG in v0.1.
package config

import (
	"fmt"
	"net"
	"strconv"
)

// Config is the server's settings.
type Config struct {
	// Listen is the address to serve on, BINNACLE_LISTEN - default ":8080".
	Listen string
	// Dashboard is the path of the dashboard's YAML, BINNACLE_CONFIG - required.
	Dashboard string
	// VersionFile, BINNACLE_VERSION_FILE, is an optional JSON file ({"release": ..., "commit": ...}) whose values
	// replace the ones built in - for a deploy tool that records what it deployed. Empty means the built-in ones.
	VersionFile string
	// DataDir, BINNACLE_DATA_DIR, is the folder the scratch pads and the beacons are kept in. Empty means neither.
	DataDir string
	// TitlesOff, BINNACLE_FETCH_TITLES=false, saves a beacon without asking its page for a title and description, so
	// binnacle makes no request to the internet for it.
	TitlesOff bool
	// ServiceWorkerOff, BINNACLE_SW_OFF=true, serves a service worker that deletes binnacle's caches and unregisters
	// itself, in place of the real one - the off switch for a worker that misbehaves (App Factory - Offline).
	ServiceWorkerOff bool
}

// Load reads the settings through getenv (os.Getenv in the binary, a map in tests).
func Load(getenv func(string) string) (Config, error) {
	c := Config{Listen: ":8080"}
	if v := getenv("BINNACLE_LISTEN"); v != "" {
		if err := validListen(v); err != nil {
			return Config{}, fmt.Errorf("BINNACLE_LISTEN=%q: %w", v, err)
		}
		c.Listen = v
	}
	c.Dashboard = getenv("BINNACLE_CONFIG")
	if c.Dashboard == "" {
		return Config{}, fmt.Errorf("BINNACLE_CONFIG: required - the path of the dashboard's YAML file")
	}
	c.VersionFile = getenv("BINNACLE_VERSION_FILE")
	c.DataDir = getenv("BINNACLE_DATA_DIR")
	if v := getenv("BINNACLE_SW_OFF"); v != "" {
		off, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("BINNACLE_SW_OFF=%q: want true or false", v)
		}
		c.ServiceWorkerOff = off
	}
	if v := getenv("BINNACLE_FETCH_TITLES"); v != "" {
		on, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("BINNACLE_FETCH_TITLES=%q: want true or false", v)
		}
		c.TitlesOff = !on
	}
	return c, nil
}

func validListen(v string) error {
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		return fmt.Errorf("want host:port or :port")
	}
	if host != "" && net.ParseIP(host) == nil && host != "localhost" {
		return fmt.Errorf("host must be an IP address or localhost")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("port must be 1-65535")
	}
	return nil
}
