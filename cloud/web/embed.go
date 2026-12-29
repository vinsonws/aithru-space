package web

import "embed"

// Files contains the Cloud pages and their static assets.
//
//go:embed index.html home.html assets
var Files embed.FS
