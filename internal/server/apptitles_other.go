//go:build !windows

package server

import "errors"

func sqliteRows(dbPath, query string, ncols int) ([][]string, error) {
	return nil, errors.New("reading app sqlite titles is only supported on Windows")
}
