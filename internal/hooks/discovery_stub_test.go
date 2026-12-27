package hooks

import (
	"path/filepath"
	"testing"
)

func TestEmptyHookRemnant(t *testing.T) {
	root := isolateAgentConfigs(t)
	for _, id := range []string{"gemini", "cursor", "qwen"} {
		fixtureFile(t, ConfigPath(id), `{ "hooks": {} }`)
		if Status(id, "").Installed {
			t.Fatal("stub listed", id)
		}
		fixtureFile(t, filepath.Join(root, "bin", id+".cmd"), "@exit /b 0")
		if !Status(id, "").Installed {
			t.Fatal("executable hidden", id)
		}
	}
}
