// Package schema embeds the config's JSON Schema, so binnacle check validates against the same file editors use.
package schema

import _ "embed"

// JSON is binnacle.schema.json.
//
//go:embed binnacle.schema.json
var JSON []byte

// URL is the schema's $id; IncludeURL points at the definition an included file is checked against.
const (
	URL        = "https://github.com/adegoodyer/binnacle/schema/binnacle.schema.json"
	IncludeURL = URL + "#/$defs/includeFile"
)
