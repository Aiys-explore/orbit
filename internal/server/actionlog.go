package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"orbit/internal/config"
)

// appendActionLog appends one JSON line to <dataDir>/actions.log. Logging
// failures are ignored so they never change a request's result.
func appendActionLog(fields map[string]any) {
	dir, err := config.EnsureDataDir()
	if err != nil {
		return
	}
	fields["ts"] = time.Now().Format(time.RFC3339)
	line, err := json.Marshal(fields)
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "actions.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}
