package server

import (
	"encoding/json"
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
	t.Setenv("MINIMAX_DATA_DIR", t.TempDir())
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
	t.Setenv("MINIMAX_DATA_DIR", t.TempDir())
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

func TestJudgeMiniModelsUseMiniMaxConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", dir)
	t.Setenv("CODEX_HOME", t.TempDir())
	cfg := `provider:
  minimax:
    name: MiniMax
    models:
      MiniMax-M3.1-Flash:
        name: M3.1-Flash
      MiniMax-M4:
        name: M4
        variants:
          none-thinking:
            thinking:
              type: disabled
        thinking:
          effortOptions:
            - low
            - high
            - default
          defaultEffort: high
    model_order:
      - MiniMax-M4
      - MiniMax-M3.1-Flash
custom_provider:
  magpie:
    name: magpie
    enabled: true
    models:
      zcode~GLM-5.4:
        name: GLM-5.4 · ZCode
        thinking:
          effortOptions: [ low, high, max ]
          defaultEffort: high
      trae-cn~step-5-preview-max:
        name: Step-5 (Max) · Trae CN
        thinking:
          effortOptions: [ low, high ]
  disabled-provider:
    enabled: false
    models:
      off-model:
        name: Off
defaultModel: minimax/MiniMax-M4
`
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"minimax/MiniMax-M4", "minimax/MiniMax-M3.1-Flash", "custom_provider:magpie/zcode~GLM-5.4", "custom_provider:magpie/trae-cn~step-5-preview-max"}
	if got := miniModelIDs(); !slices.Equal(got, wantIDs) {
		t.Fatalf("mini models = %v", got)
	}
	labels := miniModelLabels()
	if labels["minimax/MiniMax-M4"] != "M4" || labels["custom_provider:magpie/zcode~GLM-5.4"] != "GLM-5.4 · ZCode" {
		t.Fatalf("mini labels = %v", labels)
	}
	levels := judgeLevels()
	if !slices.Equal(levels["minimax/MiniMax-M4"], []string{"low", "high"}) || !slices.Equal(levels["custom_provider:magpie/zcode~GLM-5.4"], []string{"low", "high", "max"}) {
		t.Fatalf("mini levels = %v", levels)
	}
	if _, ok := levels["minimax/MiniMax-M3.1-Flash"]; ok {
		t.Fatal("model without effort options exposes levels")
	}
	if !validEngine("minimax-code", "custom_provider:magpie/zcode~GLM-5.4") || validEngine("minimax-code", "minimax/MiniMax-M3#thinking") || validEngine("minimax-code", "minimax-code/MiniMax-M4") {
		t.Fatal("mini model validation")
	}
	if !validEffort("minimax-code", "minimax/MiniMax-M4", "high") || validEffort("minimax-code", "minimax/MiniMax-M4", "medium") || validEffort("minimax-code", "custom_provider:magpie/zcode~GLM-5.4", "xhigh") || validEffort("minimax-code", "minimax/MiniMax-M3.1-Flash", "high") {
		t.Fatal("mini effort validation")
	}
	if !validEffort("minimax-code", "custom_provider:magpie/zcode~GLM-5.4", "") {
		t.Fatal("empty effort should follow model default")
	}
}

func TestJudgeMiniCatalogFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", dir)
	t.Setenv("CODEX_HOME", t.TempDir())
	if got := miniModelIDs(); !slices.Equal(got, miniModels) {
		t.Fatalf("missing config models = %v", got)
	}
	if !validEngine("minimax-code", "minimax/MiniMax-M4") || !validEffort("minimax-code", "minimax/MiniMax-M4", "high") || validEffort("minimax-code", "minimax/MiniMax-M4", "ultra") {
		t.Fatal("fallback model validation")
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("not: [yaml\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := miniModelIDs(); !slices.Equal(got, miniModels) {
		t.Fatalf("broken config models = %v", got)
	}
}

func TestJudgeMiniSettingsAndCatalog(t *testing.T) {
	s, _, _ := workFixture(t)
	dir := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", dir)
	t.Setenv("CODEX_HOME", t.TempDir())
	cfg := `provider:
  minimax:
    models:
      MiniMax-M4:
        name: M4
        thinking:
          effortOptions:
            - low
            - high
custom_provider:
  magpie:
    enabled: true
    models:
      zcode~GLM-5.4:
        name: GLM-5.4 · ZCode
        thinking:
          effortOptions: [ low, high, max ]
`
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/work-judge", nil)
	req.Header.Set("X-Orbit-Token", s.Token)
	w := httptest.NewRecorder()
	s.handleJudge(w, req)
	var list struct {
		MiniModels []string            `json:"miniModels"`
		MiniLabels map[string]string   `json:"miniLabels"`
		Efforts    map[string][]string `json:"efforts"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil {
		t.Fatalf("GET /api/work-judge = %d %s", w.Code, w.Body.String())
	}
	if !slices.Equal(list.MiniModels, []string{"minimax/MiniMax-M4", "custom_provider:magpie/zcode~GLM-5.4"}) || list.MiniLabels["custom_provider:magpie/zcode~GLM-5.4"] != "GLM-5.4 · ZCode" || !slices.Equal(list.Efforts["custom_provider:magpie/zcode~GLM-5.4"], []string{"low", "high", "max"}) {
		t.Fatalf("GET catalog = %+v", list)
	}
	post := func(body string) int {
		req := httptest.NewRequest("POST", "/api/work-judge/settings", strings.NewReader(body))
		req.Header.Set("X-Orbit-Token", s.Token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.handleAutoJudge(w, req)
		return w.Code
	}
	if code := post(`{"project":"@default","agent":"minimax-code","model":"custom_provider:magpie/zcode~GLM-5.4","effort":"high","enabled":true,"confirm":true}`); code != 200 {
		t.Fatalf("mini model settings = %d", code)
	}
	if d := (&Server{}).judgeDefaults(); d.Agent != "minimax-code" || d.Model != "custom_provider:magpie/zcode~GLM-5.4" || d.Effort != "high" || !d.Enabled {
		t.Fatalf("saved mini defaults = %+v", d)
	}
	if code := post(`{"project":"@default","agent":"minimax-code","model":"custom_provider:magpie/zcode~GLM-5.4","effort":"medium","enabled":true,"confirm":true}`); code != 400 {
		t.Fatalf("unsupported mini effort = %d", code)
	}
	if code := post(`{"project":"@default","agent":"minimax-code","model":"minimax/MiniMax-M3#thinking","enabled":true,"confirm":true}`); code != 400 {
		t.Fatalf("stale mini model settings = %d", code)
	}
}
