package hooks

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// legacyExe matches the executable names used by the old Agent HUD and the
// earlier Agent HUD Go builds. Only the file name token is checked, so an Orbit
// executable that lives in a directory containing "AgentHUD-Go" still counts
// as ours.
var legacyExe = regexp.MustCompile(`(?i)(?:^|[\\/"'\s])(?:agent-hud|agent-hud-go|agenthud-go)\.exe(?:$|[\\/"'\s])`)

func isOurs(v any, agent string) bool {
	raw, err := json.Marshal(v)
	if err != nil {
		return false
	}
	lower := strings.ToLower(string(raw))
	// Never adopt handlers from the old Agent HUD or the earlier Agent HUD Go
	// builds; they keep working untouched until the user removes them.
	if legacyExe.MatchString(lower) {
		return false
	}
	target := strings.ToLower(agent)
	if strings.Contains(lower, `"hook"`) && strings.Contains(lower, `"--agent"`) &&
		strings.Contains(lower, `"`+target+`"`) {
		return true
	}
	return strings.Contains(lower, "hook --agent "+target)
}

func readJSONObject(path string) (map[string]any, error) {
	root := map[string]any{}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return root, nil
		}
		return nil, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return root, nil
	}
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("%s 不是有效的 JSON: %w", path, err)
	}
	if root == nil {
		root = map[string]any{}
	}
	return root, nil
}

func writeJSONObject(path string, root map[string]any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".orbit.tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func ensureObject(parent map[string]any, key string) map[string]any {
	if v, ok := parent[key].(map[string]any); ok && v != nil {
		return v
	}
	v := map[string]any{}
	parent[key] = v
	return v
}

func groupsAsSlice(v any) []any {
	if arr, ok := v.([]any); ok {
		return arr
	}
	return []any{}
}

func removeOursFromGroups(groups []any, agent string) []any {
	out := make([]any, 0, len(groups))
	for _, g := range groups {
		group, ok := g.(map[string]any)
		if !ok {
			out = append(out, g)
			continue
		}
		handlers, ok := group["hooks"].([]any)
		if !ok {
			out = append(out, g)
			continue
		}
		kept := make([]any, 0, len(handlers))
		for _, h := range handlers {
			if !isOurs(h, agent) {
				kept = append(kept, h)
			}
		}
		if len(kept) == len(handlers) {
			out = append(out, g)
			continue
		}
		if len(kept) == 0 {
			continue
		}
		group["hooks"] = kept
		out = append(out, group)
	}
	return out
}

func addGroupHandler(hooks map[string]any, event, agent string, handler map[string]any) {
	groups := removeOursFromGroups(groupsAsSlice(hooks[event]), agent)
	groups = append(groups, map[string]any{"hooks": []any{handler}})
	hooks[event] = groups
}

func addNestedHandler(events map[string]any, event, agent string, handler map[string]any) {
	groups := removeOursFromGroups(groupsAsSlice(events[event]), agent)
	groups = append(groups, map[string]any{"hooks": []any{handler}})
	events[event] = groups
}

func removeOursFromRoot(root map[string]any, agent string, nested bool) {
	hooks, ok := root["hooks"].(map[string]any)
	if !ok {
		return
	}
	target := hooks
	if nested {
		if ev, ok := hooks["events"].(map[string]any); ok {
			target = ev
		} else {
			return
		}
	}
	for event, v := range target {
		groups := groupsAsSlice(v)
		cleaned := removeOursFromGroups(groups, agent)
		if len(cleaned) == 0 {
			delete(target, event)
		} else {
			target[event] = cleaned
		}
	}
	// Clean up containers that only held Orbit handlers.
	if nested && len(target) == 0 {
		delete(hooks, "events")
	}
	if len(hooks) == 0 || (len(hooks) == 1 && hooks["enabled"] == true) {
		delete(root, "hooks")
	}
	if agent == "minimax-code" && len(root) == 1 && root["enabled"] == true {
		delete(root, "enabled")
	}
}

func containsOurs(root map[string]any, agent string) bool {
	hooks, ok := root["hooks"].(map[string]any)
	if !ok {
		return false
	}
	target := hooks
	if agent == "zcode" {
		if ev, ok := hooks["events"].(map[string]any); ok {
			target = ev
		} else {
			return false
		}
	}
	found := false
	for _, v := range target {
		for _, g := range groupsAsSlice(v) {
			group, ok := g.(map[string]any)
			if !ok {
				continue
			}
			for _, h := range groupsAsSlice(group["hooks"]) {
				if isOurs(h, agent) {
					found = true
				}
			}
		}
	}
	return found
}

// normalizeExeText makes executable paths comparable across slash styles,
// case differences and PowerShell single-quote escaping.
func normalizeExeText(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, `''`, "'")
	return strings.ReplaceAll(s, `\`, "/")
}

// handlerRunsExe reports whether any string in a hook handler launches exe,
// including PowerShell -EncodedCommand payloads used for commandWindows.
func handlerRunsExe(v any, exe string) bool {
	needle := normalizeExeText(strings.TrimSpace(exe))
	if needle == "" {
		return false
	}
	hit := false
	var walk func(any)
	walk = func(x any) {
		if hit {
			return
		}
		switch t := x.(type) {
		case string:
			lower := strings.ToLower(t)
			if i := strings.Index(lower, "-encodedcommand "); i >= 0 {
				b64 := strings.TrimSpace(t[i+len("-encodedcommand "):])
				if raw, err := base64.StdEncoding.DecodeString(b64); err == nil && len(raw)%2 == 0 {
					var b strings.Builder
					b.Grow(len(raw) / 2)
					for j := 0; j+1 < len(raw); j += 2 {
						b.WriteRune(rune(uint16(raw[j]) | uint16(raw[j+1])<<8))
					}
					t = b.String()
				}
			}
			if strings.Contains(normalizeExeText(t), needle) {
				hit = true
			}
		case map[string]any:
			for _, v := range t {
				walk(v)
			}
		case []any:
			for _, v := range t {
				walk(v)
			}
		}
	}
	walk(v)
	return hit
}

// hooksInstalledFor reports whether Orbit's handlers exist and every one of
// them launches the current executable. A handler left over from an older
// install path still matches isOurs, but on Windows its commandWindows entry
// would fail, so it must not be reported as connected.
func hooksInstalledFor(root map[string]any, agent, exe string) bool {
	hooks, ok := root["hooks"].(map[string]any)
	if !ok {
		return false
	}
	target := hooks
	if agent == "zcode" {
		if ev, ok := hooks["events"].(map[string]any); ok {
			target = ev
		} else {
			return false
		}
	}
	found := false
	for _, v := range target {
		for _, g := range groupsAsSlice(v) {
			group, ok := g.(map[string]any)
			if !ok {
				continue
			}
			for _, h := range groupsAsSlice(group["hooks"]) {
				if !isOurs(h, agent) {
					continue
				}
				if strings.TrimSpace(exe) != "" && !handlerRunsExe(h, exe) {
					return false
				}
				found = true
			}
		}
	}
	return found
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
