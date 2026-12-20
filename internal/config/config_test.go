package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"orbit/internal/model"
)

func TestDataDirOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ORBIT_DATA_DIR", dir)
	if got := DataDir(); got != dir {
		t.Fatalf("DataDir = %q, want %q", got, dir)
	}
	if _, err := EnsureDataDir(); err != nil {
		t.Fatalf("EnsureDataDir: %v", err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("data dir not created: %v", err)
	}
	if DaemonFile() != filepath.Join(dir, "daemon.json") {
		t.Fatalf("DaemonFile = %q", DaemonFile())
	}
	if StateFile() != filepath.Join(dir, "state.json") {
		t.Fatalf("StateFile = %q", StateFile())
	}
	if TasksFile() != filepath.Join(dir, "tasks.json") {
		t.Fatalf("TasksFile = %q", TasksFile())
	}
	if SettingsFile() != filepath.Join(dir, "settings.json") {
		t.Fatalf("SettingsFile = %q", SettingsFile())
	}
}

func TestTokenRandom(t *testing.T) {
	a := Token()
	b := Token()
	if len(a) != 48 || len(b) != 48 {
		t.Fatalf("token lengths = %d, %d", len(a), len(b))
	}
	if a == b || a == "" {
		t.Fatal("tokens should be random")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	want := Settings{
		ACPCommand: []string{"npx", "-y", "@minimax-ai/code-acp", "acp"},
		ACPCwd:     `C:\work\demo`,
	}
	if err := SaveSettings(want); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	got := LoadSettings()
	if !reflect.DeepEqual(got.ACPCommand, want.ACPCommand) || got.ACPCwd != want.ACPCwd {
		t.Fatalf("settings = %+v", got)
	}
	if got.UpdatedAt == 0 {
		t.Fatal("UpdatedAt not set")
	}
}

func TestDaemonInfoRoundTrip(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	info := model.DaemonInfo{
		PID:       os.Getpid(),
		Port:      12345,
		Token:     "tok",
		URL:       "http://127.0.0.1:12345",
		StartedAt: 1700000000000,
	}
	if err := WriteDaemonInfo(info); err != nil {
		t.Fatalf("WriteDaemonInfo: %v", err)
	}
	got, err := ReadDaemonInfo()
	if err != nil {
		t.Fatalf("ReadDaemonInfo: %v", err)
	}
	if got != info {
		t.Fatalf("daemon info = %+v, want %+v", got, info)
	}
	// A different port must not delete another daemon's info.
	RemoveDaemonInfo(info.Port + 1)
	if _, err := ReadDaemonInfo(); err != nil {
		t.Fatalf("RemoveDaemonInfo removed mismatched port: %v", err)
	}
	RemoveDaemonInfo(info.Port)
	if _, err := ReadDaemonInfo(); err == nil {
		t.Fatal("RemoveDaemonInfo did not remove matching daemon info")
	}
}
