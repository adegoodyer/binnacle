package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"BINNACLE_CONFIG": "/etc/binnacle/binnacle.yaml"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.Dashboard != "/etc/binnacle/binnacle.yaml" {
		t.Errorf("got %+v", c)
	}
}

// UAT 1.2: no BINNACLE_CONFIG stops the start, naming it
func TestLoadNeedsTheConfig(t *testing.T) {
	if _, err := Load(env(nil)); err == nil || !strings.Contains(err.Error(), "BINNACLE_CONFIG") {
		t.Fatalf("want an error naming BINNACLE_CONFIG, got %v", err)
	}
}

func TestLoadListen(t *testing.T) {
	for _, tc := range []struct {
		value string
		ok    bool
	}{
		{":9090", true},
		{"127.0.0.1:8080", true},
		{"localhost:8080", true},
		{"[::1]:8080", true},
		{"8080", false},
		{":0", false},
		{":70000", false},
		{"example.com:8080", false},
		{":http", false},
	} {
		c, err := Load(env(map[string]string{"BINNACLE_LISTEN": tc.value, "BINNACLE_CONFIG": "/etc/binnacle/binnacle.yaml"}))
		if tc.ok && (err != nil || c.Listen != tc.value) {
			t.Errorf("%q: got %q, %v", tc.value, c.Listen, err)
		}
		// a refusal names the variable, so the log says what to fix
		if !tc.ok && (err == nil || !strings.Contains(err.Error(), "BINNACLE_LISTEN")) {
			t.Errorf("%q: want an error naming BINNACLE_LISTEN, got %v", tc.value, err)
		}
	}
}

// BINNACLE_SW_OFF is the service worker's off switch: off only when it says so, and a typo stops the start
func TestServiceWorkerOff(t *testing.T) {
	for v, want := range map[string]bool{"": false, "false": false, "true": true, "1": true} {
		c, err := Load(func(k string) string {
			return map[string]string{"BINNACLE_CONFIG": "x.yaml", "BINNACLE_SW_OFF": v}[k]
		})
		if err != nil || c.ServiceWorkerOff != want {
			t.Errorf("%q: %v %v", v, c.ServiceWorkerOff, err)
		}
	}
	if _, err := Load(func(k string) string {
		return map[string]string{"BINNACLE_CONFIG": "x.yaml", "BINNACLE_SW_OFF": "yess"}[k]
	}); err == nil {
		t.Error("a typo should stop the start")
	}
}

func TestFetchTitles(t *testing.T) {
	for v, off := range map[string]bool{"": false, "true": false, "false": true} {
		c, err := Load(func(k string) string {
			return map[string]string{"BINNACLE_CONFIG": "x.yaml", "BINNACLE_FETCH_TITLES": v}[k]
		})
		if err != nil || c.TitlesOff != off {
			t.Errorf("%q: off is %v, want %v (%v)", v, c.TitlesOff, off, err)
		}
	}
	if _, err := Load(func(k string) string {
		return map[string]string{"BINNACLE_CONFIG": "x.yaml", "BINNACLE_FETCH_TITLES": "maybe"}[k]
	}); err == nil {
		t.Error("a wrong value was taken")
	}
}
