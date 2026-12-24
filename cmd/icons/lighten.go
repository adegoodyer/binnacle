package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// lightInk is what a dark icon is redrawn in for the dark theme.
const lightInk = "#f4f4f5"

// paint matches a colour an SVG draws with, as an attribute or in a style.
var paint = regexp.MustCompile(`(?i)\b((?:fill|stroke|stop-color)\s*[:=]\s*["']?\s*)(#[0-9a-f]+|[a-z]+(?:\([^)]*\))?)`)

// lighten redraws an icon that is only dark colours, which would vanish on a dark background, in one light colour. It
// leaves an icon alone (false) when any of its colours can be seen there, or can't be read by this simple rule.
func lighten(svg []byte) ([]byte, bool) {
	if strings.Contains(string(svg), "<image") {
		return nil, false
	}
	drawn := false
	for _, m := range paint.FindAllSubmatch(svg, -1) {
		switch v := strings.ToLower(string(m[2])); {
		case unpainted(v):
		case dark(v):
			drawn = true
		default:
			return nil, false
		}
	}
	if !drawn {
		return nil, false
	}
	return paint.ReplaceAllFunc(svg, func(b []byte) []byte {
		m := paint.FindSubmatch(b)
		if unpainted(strings.ToLower(string(m[2]))) {
			return b
		}
		return append(append([]byte{}, m[1]...), lightInk...)
	}), true
}

func unpainted(v string) bool {
	return v == "none" || v == "transparent" || strings.HasPrefix(v, "var(")
}

// dark says whether a colour has too little contrast with a dark background: under 2:1 against the dark theme's panel.
func dark(v string) bool {
	if v == "black" || v == "currentcolor" { // currentColor is black in an image
		return true
	}
	h, ok := strings.CutPrefix(v, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if !ok || len(h) != 6 || err != nil {
		return false
	}
	linear := func(c uint64) float64 {
		s := float64(c&0xff) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(n>>16)+0.7152*linear(n>>8)+0.0722*linear(n) < 0.06
}
