package update

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A long-lived child keeps its original image mapped after an upgrade,
// like a stdio MCP server still attached to an older client.
func TestUpdateMappedImage(t *testing.T) {
	if os.Getenv("ORBIT_TEST_MAPPED_CHILD") == "1" {
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = copyFile(self, exe); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestUpdateMappedImage$")
	cmd.Env = append(os.Environ(), "ORBIT_TEST_MAPPED_CHILD=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}
	defer func() {
		if cmd.ProcessState == nil {
			stop()
		}
	}()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("child: %q %v", line, err)
	}
	staged := exe + ".new"
	for _, version := range []string{"second", "third", "fourth"} {
		if err := os.WriteFile(staged, []byte(version), 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := Commit(exe, &Prepared{Staged: staged}); err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		checkImage(t, exe, version)
		if !processAlive(cmd.Process.Pid) {
			t.Fatal("existing client interrupted")
		}
	}
	if err := CleanupOld(exe); err == nil {
		t.Fatal("running image was not locked")
	}
	stop()
	if err := CleanupOld(exe); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != "orbit.exe" {
		t.Fatalf("cleanup: %v %v", files, err)
	}
}

func checkImage(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("unexpected image %s, size %d: %v", path, len(data), err)
	}
}

func TestUpdateLockedBackupRestartFailure(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	old := OldPath(exe)
	staged := exe + ".new"
	for file, body := range map[string]string{old: "ancient", exe: "current", staged: "invalid PE"} {
		if err := os.WriteFile(file, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	name, err := syscall.UTF16PtrFromString(old)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)
	err = Finish(FinishOptions{Target: exe, Staged: staged, Restart: true})
	if err == nil || !strings.Contains(err.Error(), "已回滚") {
		t.Fatalf("restart: %v", err)
	}
	checkImage(t, exe, "current")
	checkImage(t, old, "ancient")
}
