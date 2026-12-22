// Package web embeds the templates and static assets, so the binary needs nothing beside it.
package web

import "embed"

// FS holds templates/ and static/.
//
//go:embed templates static
var FS embed.FS
