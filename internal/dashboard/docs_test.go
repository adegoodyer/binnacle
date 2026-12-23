package dashboard

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/adegoodyer/binnacle/schema"
)

// docs/configuration.md explains every field the schema has, and its complete examples load
func TestConfigurationGuide(t *testing.T) {
	b, err := os.ReadFile("../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	guide := string(b)
	raw, err := os.ReadFile("../../schema/binnacle.schema.json")
	if err != nil || schema.URL == "" {
		t.Fatal(err)
	}
	type props struct {
		Properties map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"properties"`
	}
	var s struct {
		props
		Defs map[string]props `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	need := func(field string) {
		if !regexp.MustCompile("`[^`\n]*\\b" + field + "\\b[^`\n]*`").MatchString(guide) {
			t.Errorf("docs/configuration.md doesn't explain %s", field)
		}
	}
	for f, v := range s.Properties {
		need(f)
		for sub := range v.Properties {
			need(sub)
		}
	}
	for _, d := range s.Defs {
		for f := range d.Properties {
			need(f)
		}
	}
	n := 0
	for _, m := range regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllStringSubmatch(guide, -1) {
		if !strings.Contains(m[1], "title:") {
			continue // a fragment
		}
		n++
		if _, probs := Load(write(t, "binnacle.yaml", m[1])); probs != nil {
			t.Errorf("an example in the guide doesn't load:\n%v\n%s", probs, m[1])
		}
	}
	if n < 4 {
		t.Errorf("only %d complete examples found", n)
	}
}
