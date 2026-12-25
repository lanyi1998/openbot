package web

import "embed"

// Dist holds the built chat and admin single-page applications.
//
//go:embed all:dist
var Dist embed.FS
