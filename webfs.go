// Package guzi holds the embed declaration for the web SPA so cmd/* can
// import it.
package guzi

import "embed"

//go:embed all:web
var WebFS embed.FS
