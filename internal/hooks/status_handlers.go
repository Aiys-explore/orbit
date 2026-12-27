package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const statusHookName = "Orbit status"

func validStatusExe(exe string) bool {
	return utf8.ValidString(exe) && !strings.ContainsAny(exe, "\r\n\x00\"‘’‚‛") &&
		strings.EqualFold(filepath.Ext(exe), ".exe") && localFile(filepath.Dir(exe), filepath.Base(exe)) != ""
}

// Gemini expects a command string and milliseconds. Cursor uses a flat
// command array with seconds. Qwen supports exec form and seconds.
func statusHandler(agent, exe string) map[string]any {
	h := map[string]any{"type": "command", "timeout": 5, "name": statusHookName}
	args := []string{"hook", "--agent", agent}
	if agent == "qwen" {
		h["command"], h["args"] = exe, args
	} else {
		h["command"] = powershellEncoded(exe, args...)
	}
	if agent == "cursor" {
		delete(h, "name")
		return h
	}
	if agent == "gemini" {
		h["timeout"] = 5000
	}
	return map[string]any{"hooks": []any{h}}
}

// Identify only entire groups we emitted. A custom matcher, an extra
// handler, or even a changed timeout makes the entry user-managed.
func statusHandlerExe(agent string, entry json.RawMessage) string {
	obj, err := parseStatusObject(entry)
	if err != nil {
		return ""
	}
	if agent != "cursor" {
		var nested []json.RawMessage
		if len(obj.keys) != 1 || json.Unmarshal(obj.values["hooks"], &nested) != nil || len(nested) != 1 {
			return ""
		}
		obj, err = parseStatusObject(nested[0])
		if err != nil {
			return ""
		}
	}
	var command string
	if json.Unmarshal(obj.values["command"], &command) != nil {
		return ""
	}
	exe := command
	if agent != "qwen" {
		decoded := decodePowerShellText(command)
		_, tail, ok := strings.Cut(decoded, "; & '")
		if !ok {
			return ""
		}
		path, ok := strings.CutSuffix(tail, "' 'hook' '--agent' '"+agent+"'")
		if !ok {
			return ""
		}
		exe = strings.ReplaceAll(path, "''", "'")
	}
	if !validStatusExe(exe) {
		return ""
	}
	// Compare normalized JSON so reformatting or a key reorder is harmless.
	var actual map[string]any
	dec := json.NewDecoder(bytes.NewReader(entry))
	dec.UseNumber()
	if dec.Decode(&actual) != nil {
		return ""
	}
	got, _ := json.Marshal(actual)
	want, _ := json.Marshal(statusHandler(agent, exe))
	if !bytes.Equal(got, want) {
		return ""
	}
	return exe
}

func statusConfig(data []byte, agent string, removing bool) (statusObject, statusObject, error) {
	root, err := parseStatusObject(data)
	if err != nil {
		return root, statusObject{}, err
	}
	h, err := parseStatusObject(root.values["hooks"])
	if err != nil {
		return root, h, err
	}
	if agent == "cursor" {
		switch string(root.values["version"]) {
		case "1":
		case "":
			if len(h.keys) > 0 {
				return root, h, errConfigShape
			}
			root.set("version", json.RawMessage("1"))
		default:
			return root, h, errConfigShape
		}
	}
	if !removing && agent != "cursor" {
		flags, err := parseStatusObject(root.values["hooksConfig"])
		if err != nil {
			return root, h, err
		}
		var disabled []string
		if v := h.values["disabled"]; v != nil && json.Unmarshal(v, &disabled) != nil {
			return root, h, errConfigShape
		}
		if string(flags.values["enabled"]) == "false" || string(root.values["disableAllHooks"]) == "true" || slices.Contains(disabled, statusHookName) {
			return root, h, errors.New("客户端已禁用 Hook，已保留原设置。")
		}
	}
	return root, h, nil
}

func statusEntries(raw json.RawMessage) ([]json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil, errConfigShape
	}
	for _, entry := range entries {
		if len(entry) == 0 || entry[0] != '{' {
			return nil, errConfigShape
		}
	}
	return entries, nil
}

func checkStatusHooks(data []byte, agent, exe string) (bool, error) {
	_, h, err := statusConfig(data, agent, false)
	if err != nil {
		return false, err
	}
	for _, event := range extendedClients[agent].events {
		entries, err := statusEntries(h.values[event])
		if err != nil {
			return false, err
		}
		found := false
		for _, entry := range entries {
			if path := statusHandlerExe(agent, entry); path != "" {
				if found || exe != "" && !strings.EqualFold(filepath.Clean(path), filepath.Clean(exe)) {
					return false, nil
				}
				found = true
			}
		}
		if !found {
			return false, nil
		}
	}
	return true, nil
}

func updateStatusHooks(data []byte, agent, exe string, install bool) ([]byte, error) {
	root, h, err := statusConfig(data, agent, !install)
	if err != nil {
		return nil, err
	}
	var replacement []byte
	if install {
		replacement, _ = json.Marshal(statusHandler(agent, exe))
	}
	changed := false
	for _, event := range extendedClients[agent].events {
		entries, err := statusEntries(h.values[event])
		if err != nil {
			return nil, err
		}
		var kept [][]byte
		found, edit := false, false
		for _, entry := range entries {
			path := statusHandlerExe(agent, entry)
			if path == "" {
				kept = append(kept, entry)
				continue
			}
			if !install || found {
				edit = true
				continue
			}
			found = true
			if path == exe {
				kept = append(kept, entry)
			} else {
				kept = append(kept, replacement)
				edit = true
			}
		}
		if install && !found {
			kept = append(kept, replacement)
			edit = true
		}
		if !edit {
			continue
		}
		changed = true
		if len(kept) == 0 {
			delete(h.values, event)
		} else {
			h.set(event, append(append([]byte{'['}, bytes.Join(kept, []byte(", "))...), ']'))
		}
	}
	if !changed {
		return data, nil
	}
	if len(h.values) == 0 {
		delete(root.values, "hooks")
	} else {
		root.set("hooks", h.encode())
	}
	return root.encode(), nil
}
