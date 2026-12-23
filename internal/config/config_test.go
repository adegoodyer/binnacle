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
