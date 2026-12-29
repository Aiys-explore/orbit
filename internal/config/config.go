package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"orbit/internal/model"
)

// DataDir returns the per-user data directory for Orbit.
func DataDir() string {
	if override := os.Getenv("ORBIT_DATA_DIR"); override != "" {
		return override
	}
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			return filepath.Join(local, "Orbit")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".orbit"
	}
	return filepath.Join(home, ".orbit")
}

// EnsureDataDir creates the data directory.
func EnsureDataDir() (string, error) {
	dir := DataDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func DaemonFile() string { return filepath.Join(DataDir(), "daemon.json") }
func StateFile() string  { return filepath.Join(DataDir(), "state.json") }
func TasksFile() string  { return filepath.Join(DataDir(), "tasks.json") }
func SettingsFile() string {
	return filepath.Join(DataDir(), "settings.json")
}

// Token generates a random local API token.
func Token() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "orbit-local-token"
	}
	return hex.EncodeToString(b)
}

// WriteDaemonInfo atomically writes daemon.json.
func WriteDaemonInfo(info model.DaemonInfo) error {
	dir, err := EnsureDataDir()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "daemon.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	// A reader may briefly hold the crashed instance's descriptor without
	// FILE_SHARE_DELETE. Keep atomic replacement and the startup lock until
	// publication succeeds. Never unlink the descriptor to work around it.
	dest := filepath.Join(dir, "daemon.json")
	for delay := 25 * time.Millisecond; ; delay *= 2 {
		err := os.Rename(tmp, dest)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" || delay > 1600*time.Millisecond ||
			(!errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.Errno(32))) {
			_ = os.Remove(tmp)
			return err
		}
		time.Sleep(delay)
	}
}

// ReadDaemonInfo reads daemon.json written by a running daemon.
func ReadDaemonInfo() (model.DaemonInfo, error) {
	var info model.DaemonInfo
	data, err := os.ReadFile(DaemonFile())
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return info, err
	}
	if info.URL == "" || info.Port == 0 {
		return info, errors.New("daemon info is incomplete")
	}
	return info, nil
}

// RemoveDaemonInfo removes daemon.json if it points at this process.
func RemoveDaemonInfo(port int) {
	info, err := ReadDaemonInfo()
	if err == nil && port != 0 && info.Port != port {
		return
	}
	_ = os.Remove(DaemonFile())
}

// Settings stores user preferences for the local app.
type Settings struct {
	UsageUnit  string   `json:"usageUnit,omitempty"`
	ACPCommand []string `json:"acpCommand,omitempty"`
	ACPCwd     string   `json:"acpCwd,omitempty"`
	UpdatedAt  int64    `json:"updatedAt,omitempty"`
}

// LoadSettings reads settings.json, returning defaults when absent.
func LoadSettings() Settings {
	s := Settings{}
	data, err := os.ReadFile(SettingsFile())
	if err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

// SaveSettings writes settings.json atomically.
func SaveSettings(s Settings) error {
	dir, err := EnsureDataDir()
	if err != nil {
		return err
	}
	s.UpdatedAt = time.Now().UnixMilli()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "settings.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, SettingsFile())
}
