package main

import "testing"

func TestLighten(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"currentColor":          {`<svg fill="currentColor"><rect style="fill:var(--bg,none)"/><path fill="currentColor"/></svg>`, `<svg fill="#f4f4f5"><rect style="fill:var(--bg,none)"/><path fill="#f4f4f5"/></svg>`},
		"black, with a clip":    {`<svg fill="none"><path fill="black"/><rect fill="transparent"/></svg>`, `<svg fill="none"><path fill="#f4f4f5"/><rect fill="transparent"/></svg>`},
		"a dark hex in a style": {`<svg><path style="fill:#606"/></svg>`, `<svg><path style="fill:#f4f4f5"/></svg>`},
		"a colour that shows":   {`<svg><path fill="#000"/><path fill="#ff8800"/></svg>`, ""},
		"white on black":        {`<svg><path fill="black"/><path fill="white"/></svg>`, ""},
		"a gradient":            {`<svg><path fill="url(#a)"/></svg>`, ""},
		"no colour to go by":    {`<svg><path d="M0 0"/></svg>`, ""},
		"an embedded picture":   {`<svg><path fill="#000"/><image href="data:image/png;base64,AA"/></svg>`, ""},
	} {
		got, ok := lighten([]byte(tc.in))
		if ok != (tc.want != "") || string(got) != tc.want {
			t.Errorf("%s: %q, %v - want %q", name, got, ok, tc.want)
		}
	}
}
