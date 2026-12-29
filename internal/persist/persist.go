// Package persist writes Orbit JSON state files atomically, versions their
// schema, and quarantines unreadable files instead of overwriting them.
package persist

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// CurrentSchemaVersion is written into state.json and tasks.json. Files
// without the field are treated as version 0 and load unchanged.
const CurrentSchemaVersion = 1

// WriteJSON marshals v and replaces path atomically.
func WriteJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteAtomic(path, data)
}

// WriteCompactJSON encodes the frequently rewritten session history without
// making a copy for indentation. The destination changes only on success.
func WriteCompactJSON(path string, v any) error {
	return writeAtomic(path, func(f *os.File) error { return json.NewEncoder(f).Encode(v) })
}

// WriteAtomic writes data to a sibling temp file, fsyncs it, then renames
// over path so a crash cannot leave a truncated JSON document.
func WriteAtomic(path string, data []byte) error {
	return writeAtomic(path, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	})
}

func writeAtomic(path string, write func(*os.File) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	writeErr := write(f)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil {
		_ = os.Remove(tmp)
		return writeErr
	}
	if syncErr != nil {
		_ = os.Remove(tmp)
		return syncErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return syncDir(dir)
}

// ReadFile returns the file contents. A missing file is reported as os.ErrNotExist.
func ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// SchemaVersion reads the optional schema_version field. Missing or
// unreadable metadata is version 0.
func SchemaVersion(data []byte) int {
	var header struct {
		SchemaVersion int `json:"schema_version"`
	}
	if json.Unmarshal(data, &header) != nil {
		return 0
	}
	return header.SchemaVersion
}

// QuarantineCorrupt moves an unreadable JSON file to
// <name>.corrupt.<timestamp>.bak so a later save cannot silently destroy it.
func QuarantineCorrupt(path string, now time.Time) (string, error) {
	if now.IsZero() {
		now = time.Now()
	}
	stamp := now.Format("20060102-150405.000")
	bak := fmt.Sprintf("%s.corrupt.%s.bak", path, stamp)
	if _, err := os.Stat(bak); err == nil {
		bak = fmt.Sprintf("%s.corrupt.%s.%d.bak", path, stamp, now.UnixNano())
	}
	if err := os.Rename(path, bak); err != nil {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return "", err
		}
		if writeErr := os.WriteFile(bak, data, 0o600); writeErr != nil {
			return "", writeErr
		}
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return bak, removeErr
		}
	}
	return bak, nil
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	_ = f.Sync()
	return nil
}
