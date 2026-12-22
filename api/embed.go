// Package api embeds the OpenAPI document served at /openapi.json.
package api

import _ "embed"

// OpenAPI is the OpenAPI 3.1 specification (JSON).
//
//go:embed openapi.json
var OpenAPI []byte
