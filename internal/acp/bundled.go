package acp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Desktop installs its ACP runtime outside PATH. Only inspect completed
// releases under the current Windows profile. Status checks never run Node.
func bundledCommand(home string) []string {
	if home == "" || !filepath.IsAbs(home) || strings.HasPrefix(home, `\\`) {
		return nil
	}
	root := filepath.Join(home, ".minimax-code", "acp-releases")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	node, err := exec.LookPath("node.exe")
	if err != nil {
		return nil
	}
	var newest int64
	var script string
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "minimax-ai__code@") {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		var stamp struct {
			Package   string
			Version   string
			NodeABI   string
			CreatedAt int64
		}
		data, err := os.ReadFile(filepath.Join(dir, "ready.json"))
		if err != nil || json.Unmarshal(data, &stamp) != nil || stamp.Package != "@minimax-ai/code" || stamp.Version == "" || stamp.NodeABI == "" || stamp.CreatedAt <= newest || entry.Name() != "minimax-ai__code@"+stamp.Version+"-abi"+stamp.NodeABI {
			continue
		}
		path := filepath.Join(dir, "node_modules", "@minimax-ai", "code", "cli.js")
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			newest, script = stamp.CreatedAt, path
		}
	}
	if script == "" {
		return nil
	}
	return []string{node, script, "acp", "--no-ptc"}
}
