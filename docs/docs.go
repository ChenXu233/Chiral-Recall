// Package docs exposes the hand-maintained OpenAPI specification. swagger.json
// is the single source of truth; this package embeds it so the binary can serve
// the spec without a code-generation step.
package docs

import _ "embed"

// SwaggerJSON is the OpenAPI 2.0 document maintained in swagger.json.
//
//go:embed swagger.json
var SwaggerJSON []byte
