package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"orbit/internal/model"
)

// codexThreadNameEntry is one line of Codex's session_index.jsonl.
type codexThreadNameEntry struct {
	ID         string `json:"id"`
	ThreadName string `json:"thread_name"`
}

func codexHomeDir() string {
	if dir := strings.TrimSpace(os.Getenv("CODEX_HOME")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// codexThreadNames reads the latest thread_name per thread id from Codex's
// session index. Later lines win so conversation renames are reflected.
func codexThreadNames() map[string]string {
	home := codexHomeDir()
	if home == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(home, "session_index.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	names := map[string]string{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var entry codexThreadNameEntry
		if json.Unmarshal(line, &entry) != nil {
			continue
		}
		id := strings.TrimSpace(entry.ID)
		name := strings.TrimSpace(entry.ThreadName)
		if id != "" && name != "" {
			names[id] = name
		}
	}
	return names
}

// applyCodexThreadNamesWith replaces Codex session titles with the names shown
// in the Codex app. Sessions without an indexed name keep their existing title.
func applyCodexThreadNamesWith(sessions []model.Session, names map[string]string) {
	if len(names) == 0 {
		return
	}
	for i := range sessions {
		if sessions[i].Agent != "codex" {
			continue
		}
		if name := names[sessions[i].SessionID]; name != "" {
			sessions[i].Title = name
			sessions[i].AppTitle = name
		}
	}
}

// applyCodexThreadNames applies the names read from Codex's session index.
func applyCodexThreadNames(sessions []model.Session) {
	applyCodexThreadNamesWith(sessions, codexThreadNames())
}
