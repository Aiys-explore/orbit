package web

import (
	"embed"
	"io/fs"
)

//go:embed assets/*
var files embed.FS

// Assets returns the embedded web UI file system rooted at assets/.
func Assets() fs.FS {
	sub, err := fs.Sub(files, "assets")
	if err != nil {
		panic(err)
	}
	return sub
}
