package server

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestJudgeModelsUseCodexCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Codex replaces models_cache.json with model_catalog_json; the cache entry
	// must not leak into the picker once the override parses.
	write("models_cache.json", `{"models":[{"slug":"cache-only","visibility":"list"}]}`)
	write("config.toml", "model = \"gpt-6.3-astra\"\nmodel_catalog_json = \"catalog.json\" # Magpie\n\n[profiles.ignored]\nmodel_catalog_json = \"missing.json\"\n")
	write("catalog.json", `{"models":[
		{"slug":"gpt-6.3-astra","visibility":"list","supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},{"effort":"persistent"}]},
		{"slug":"zcode/GLM-5.4","visibility":"list","supported_reasoning_levels":[{"effort":"high"},{"effort":"max"}]},
		{"slug":"grok/grok-4.7@500k","visibility":"list","supported_reasoning_levels":[{"effort":"low"}]},
		{"slug":"gpt-6.3-astra","visibility":"list"},
		{"slug":"codex-auto-review","visibility":"hide","supported_reasoning_levels":[{"effort":"high"}]},
		{"slug":"codex/gpt-6.3-astra","visibility":"hide"},
		{"slug":"-bad","visibility":"list"},
		{"slug":"bad name","visibility":"list"}
	]}`)
	if got := judgeModels(); !slices.Equal(got, []string{"gpt-6.3-astra", "zcode/GLM-5.4", "grok/grok-4.7@500k"}) {
		t.Fatalf("models = %v", got)
	}
	levels := judgeLevels()
	if !slices.Equal(levels["zcode/GLM-5.4"], []string{"high", "max"}) || !slices.Equal(levels["gpt-6.3-astra"], []string{"low", "high"}) {
		t.Fatalf("levels = %v", levels)
	}
	if _, ok := levels["codex-auto-review"]; ok {
		t.Fatal("hidden model exposes levels")
	}
	if !validEngine("codex", "zcode/GLM-5.4") || !validEngine("codex", "grok/grok-4.7@500k") || !validEffort("codex", "zcode/GLM-5.4", "max") || validEffort("codex", "zcode/GLM-5.4", "low") {
		t.Fatal("catalog model validation")
	}
	for _, m := range []string{"codex-auto-review", "codex/gpt-6.3-astra", "cache-only", "-bad", "bad name"} {
		if validEngine("codex", m) {
			t.Fatalf("accepted %q", m)
		}
	}
	if validEngine("minimax-code", "zcode/GLM-5.4") {
		t.Fatal("Codex catalog model accepted for MiniMax Code")
	}
}

func TestJudgeModelsFallBackToCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(`{"models":[{"slug":"valid-1","visibility":"list"},{"slug":"hidden","visibility":"hide"},{"slug":"-m","visibility":"list"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := judgeModels(); !slices.Equal(got, []string{"valid-1"}) {
		t.Fatalf("cache models = %v", got)
	}
	// A missing or broken override keeps the cache instead of emptying the picker.
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("model_catalog_json = \"catalog.json\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := judgeModels(); !slices.Equal(got, []string{"valid-1"}) {
		t.Fatalf("missing catalog models = %v", got)
	}
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := judgeModels(); !slices.Equal(got, []string{"valid-1"}) {
		t.Fatalf("broken catalog models = %v", got)
	}
}

func TestJudgeSettingsAcceptCatalogModel(t *testing.T) {
	s, _, _ := workFixture(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("model_catalog_json = \"catalog.json\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(`{"models":[{"slug":"zcode/GLM-5.4","visibility":"list","supported_reasoning_levels":[{"effort":"high"},{"effort":"max"}]},{"slug":"codex-auto-review","visibility":"hide"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	post := func(body string) int {
		req := httptest.NewRequest("POST", "/api/work-judge/settings", strings.NewReader(body))
		req.Header.Set("X-Orbit-Token", s.Token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.handleAutoJudge(w, req)
		return w.Code
	}
	if code := post(`{"project":"@default","agent":"codex","model":"zcode/GLM-5.4","effort":"max","enabled":true,"confirm":true}`); code != 200 {
		t.Fatalf("catalog model settings = %d", code)
	}
	if d := (&Server{}).judgeDefaults(); d.Agent != "codex" || d.Model != "zcode/GLM-5.4" || d.Effort != "max" || !d.Enabled {
		t.Fatalf("saved defaults = %+v", d)
	}
	if code := post(`{"project":"@default","agent":"codex","model":"zcode/GLM-5.4","effort":"xhigh","enabled":true,"confirm":true}`); code != 400 {
		t.Fatalf("unsupported effort = %d", code)
	}
	if code := post(`{"project":"@default","agent":"codex","model":"codex-auto-review","enabled":true,"confirm":true}`); code != 400 {
		t.Fatalf("hidden model settings = %d", code)
	}
}

func TestJudgeCatalogAbsolutePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	catalog := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(catalog, []byte(`{"models":[{"slug":"gpt-6.3-astra","visibility":"list","supported_reasoning_levels":[{"effort":"high"}]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(fmt.Sprintf("model_catalog_json = '%s'\n", catalog)), 0600); err != nil {
		t.Fatal(err)
	}
	if got := judgeModels(); !slices.Equal(got, []string{"gpt-6.3-astra"}) {
		t.Fatalf("absolute catalog models = %v", got)
	}
}
