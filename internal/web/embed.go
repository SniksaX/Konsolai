// Package web is the local web adapter: a token-gated 127.0.0.1 server over the
// same event, interaction and session ports as the terminal frontend.
package web

import (
	"embed"
	"io/fs"
)

//go:embed dist
var embedded embed.FS

// distFS is the frontend build. The frontend track replaces the placeholder
// index; the server never serves a path outside this filesystem.
func distFS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
