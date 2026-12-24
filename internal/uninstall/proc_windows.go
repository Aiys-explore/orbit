//go:build windows

package uninstall

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procCreateToolhelp32Snapshot   = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW            = kernel32.NewProc("Process32FirstW")
	procProcess32NextW             = kernel32.NewProc("Process32NextW")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procTerminateProcess           = kernel32.NewProc("TerminateProcess")
	procGetExitCodeProcess         = kernel32.NewProc("GetExitCodeProcess")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
)

const (
	th32csSnapProcess              = 0x00000002
	processQueryLimitedInformation = 0x1000
	processTerminate               = 0x0001
	stillActive                    = 259

	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

type processEntry32W struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

func processQueriedImagePath(pid int) (string, error) {
	if pid <= 0 {
		return "", errors.New("无效的进程 ID")
	}
	handle, _, callErr := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(uint32(pid)))
	if handle == 0 {
		return "", fmt.Errorf("OpenProcess: %v", callErr)
	}
	defer procCloseHandle.Call(handle)
	var buf [1024]uint16
	size := uint32(len(buf))
	ok, _, callErr := procQueryFullProcessImageNameW.Call(handle, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size == 0 {
		return "", fmt.Errorf("QueryFullProcessImageNameW: %v", callErr)
	}
	return syscall.UTF16ToString(buf[:size]), nil
}

func processImagePath(pid int) (string, error) {
	return processQueriedImagePath(pid)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(uint32(pid)))
	if handle == 0 {
		return false
	}
	defer procCloseHandle.Call(handle)
	var code uint32
	ok, _, _ := procGetExitCodeProcess.Call(handle, uintptr(unsafe.Pointer(&code)))
	if ok == 0 {
		return false
	}
	return code == stillActive
}

func terminatePID(pid int) error {
	if pid <= 0 {
		return errors.New("无效的进程 ID")
	}
	handle, _, callErr := procOpenProcess.Call(processTerminate, 0, uintptr(uint32(pid)))
	if handle == 0 {
		return fmt.Errorf("OpenProcess: %v", callErr)
	}
	defer procCloseHandle.Call(handle)
	ok, _, callErr := procTerminateProcess.Call(handle, 1)
	if ok == 0 {
		return fmt.Errorf("TerminateProcess: %v", callErr)
	}
	return nil
}

func listProcessIDs() []processEntry32W {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return nil
	}
	defer procCloseHandle.Call(snap)
	var out []processEntry32W
	var entry processEntry32W
	entry.Size = uint32(unsafe.Sizeof(entry))
	ok, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	for ok != 0 {
		out = append(out, entry)
		entry.Size = uint32(unsafe.Sizeof(entry))
		ok, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	}
	return out
}

// terminatePathProcesses ends every other process running targetExe (for
// example orbit.exe mcp child processes that keep the executable locked).
func terminatePathProcesses(targetExe string, log func(string)) int {
	target := strings.TrimSpace(targetExe)
	if target == "" {
		return 0
	}
	if abs, err := filepath.Abs(target); err == nil {
		target = abs
	}
	target = filepath.Clean(target)
	targetBase := strings.ToLower(filepath.Base(target))
	self := os.Getpid()
	killed := 0
	var pids []int
	for _, entry := range listProcessIDs() {
		pid := int(entry.ProcessID)
		if pid == 0 || pid == self {
			continue
		}
		if strings.ToLower(syscall.UTF16ToString(entry.ExeFile[:])) != targetBase {
			continue
		}
		image, err := processImagePath(pid)
		if err != nil || !samePath(image, target) {
			continue
		}
		if err := terminatePID(pid); err != nil {
			continue
		}
		killed++
		pids = append(pids, pid)
	}
	for _, pid := range pids {
		waitProcessExit(pid, 2*time.Second)
	}
	if killed > 0 {
		log(fmt.Sprintf("✓ 已结束 %d 个残留的 Orbit 进程", killed))
	}
	return killed
}

// closeEdgePanels ends Edge app-window processes that use Orbit's fallback
// profile directory, so the profile files are no longer locked when the data
// directory is removed.
func closeEdgePanels(dataDir string, log func(string)) {
	edgeDir := filepath.Join(dataDir, "panel-edge")
	if st, err := os.Stat(edgeDir); err != nil || !st.IsDir() {
		return
	}
	script := `$d = $env:ORBIT_EDGE_PROFILE
if (-not $d) { exit 0 }
$n = 0
Get-CimInstance Win32_Process -Filter "Name='msedge.exe'" -ErrorAction SilentlyContinue | Where-Object { $_.CommandLine -and $_.CommandLine.IndexOf($d, [System.StringComparison]::OrdinalIgnoreCase) -ge 0 } | ForEach-Object {
  Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue
  $n++
}
Write-Output $n`
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.Env = append(os.Environ(), "ORBIT_EDGE_PROFILE="+edgeDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.Output()
	if err != nil {
		return
	}
	n := strings.TrimSpace(string(out))
	if n != "" && n != "0" {
		log("✓ 已关闭 " + n + " 个 Edge 回退面板窗口")
	}
}

func encodeUTF16LE(s string) []byte {
	units := utf16.Encode([]rune(s))
	raw := make([]byte, 0, len(units)*2)
	for _, u := range units {
		raw = append(raw, byte(u), byte(u>>8))
	}
	return raw
}

// scheduleSelfDeleteImpl starts a hidden PowerShell helper that waits for this
// process to exit, deletes the executables (retrying briefly while any handle
// is still being released) and removes their folders when they became empty.
// PowerShell is used with -EncodedCommand so paths with non-ASCII characters
// are preserved.
func scheduleSelfDeleteImpl(files []string) error {
	return scheduleSelfDeleteForOwner(files, os.Getpid())
}

// scheduleSelfDeleteForOwner is scheduleSelfDeleteImpl with an explicit owner
// PID. Waiting for the owner process to exit (instead of retrying for a fixed
// short window) matters because the interactive uninstaller keeps its own
// executable locked while the result message box is open, and the user may
// read that box for arbitrarily long before clicking OK. ownerPID <= 0 skips
// the wait (used by unit tests that remove unlocked temporary files).
func scheduleSelfDeleteForOwner(files []string, ownerPID int) error {
	if len(files) == 0 {
		return nil
	}
	var b strings.Builder
	if ownerPID > 0 {
		b.WriteString("$ownerPid = ")
		b.WriteString(strconv.Itoa(ownerPID))
		b.WriteString("\r\n")
		b.WriteString("$deadline = (Get-Date).AddHours(24)\r\n")
		b.WriteString("while ((Get-Date) -lt $deadline) {\r\n")
		b.WriteString("  if (-not (Get-Process -Id $ownerPid -ErrorAction SilentlyContinue)) { break }\r\n")
		b.WriteString("  Start-Sleep -Milliseconds 300\r\n")
		b.WriteString("}\r\n")
	}
	b.WriteString("$files = @(")
	for i, f := range files {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("'" + strings.ReplaceAll(f, "'", "''") + "'")
	}
	b.WriteString(")\r\n")
	b.WriteString("for ($i = 0; $i -lt 40; $i++) {\r\n")
	b.WriteString("  foreach ($f in $files) { if (Test-Path -LiteralPath $f) { Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue } }\r\n")
	b.WriteString("  $left = $false\r\n")
	b.WriteString("  foreach ($f in $files) { if (Test-Path -LiteralPath $f) { $left = $true } }\r\n")
	b.WriteString("  if (-not $left) { break }\r\n")
	b.WriteString("  Start-Sleep -Milliseconds 250\r\n")
	b.WriteString("}\r\n")
	var dirs []string
	seen := map[string]bool{}
	for _, f := range files {
		dir := filepath.Dir(f)
		key := strings.ToLower(dir)
		if seen[key] {
			continue
		}
		seen[key] = true
		dirs = append(dirs, dir)
	}
	b.WriteString("$dirs = @(")
	for i, d := range dirs {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("'" + strings.ReplaceAll(d, "'", "''") + "'")
	}
	b.WriteString(")\r\n")
	b.WriteString("for ($i = 0; $i -lt 20; $i++) {\r\n")
	b.WriteString("  $leftDir = $false\r\n")
	b.WriteString("  foreach ($d in $dirs) {\r\n")
	b.WriteString("    if (Test-Path -LiteralPath $d) {\r\n")
	b.WriteString("      try { [System.IO.Directory]::Delete($d) } catch { }\r\n")
	b.WriteString("      if (Test-Path -LiteralPath $d) { $leftDir = $true }\r\n")
	b.WriteString("    }\r\n")
	b.WriteString("  }\r\n")
	b.WriteString("  if (-not $leftDir) { break }\r\n")
	b.WriteString("  Start-Sleep -Milliseconds 500\r\n")
	b.WriteString("}\r\n")
	encoded := base64.StdEncoding.EncodeToString(encodeUTF16LE(b.String()))
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encoded)
	// The helper must not inherit the uninstaller's working directory: when
	// the exe is launched from its own folder that folder is the helper's
	// current directory, and Windows refuses to delete a directory that is a
	// live process's current directory.
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNewProcessGroup | createNoWindow}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}
