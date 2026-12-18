// Package web holds the built UI.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// DistFS is the built UI (web/dist).
func DistFS() (fs.FS, error) { return fs.Sub(dist, "dist") }
