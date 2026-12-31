//go:build ignore

// Built by check_upgrade_roundtrip.py with an explicit file argument.
// Exercise the checkout's updater against a private release feed. Never pass
// a target path or PID from outside the temporary test installation.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"orbit/internal/instance"
	"orbit/internal/update"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func require(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}

func digest(path string) string {
	v, err := update.FileSHA256(path)
	check(err)
	return v
}

func main() {
	require(len(os.Args) == 5, "expected scenario, version and two hashes")
	mode, version, oldHash, newHash := os.Args[1], os.Args[2], os.Args[3], os.Args[4]
	cwd, err := os.Getwd()
	check(err)
	self, err := os.Executable()
	check(err)
	work := filepath.Dir(self)
	build := filepath.Join(cwd, ".orbit-build-c")
	parent := filepath.Dir(cwd)
	if filepath.Base(parent) == "round10" && filepath.Base(filepath.Dir(parent)) == ".orbit-build-c" {
		build = filepath.Dir(parent)
	}
	want := filepath.Join(build, "round10", "upgrade-probe", filepath.Base(work))
	actual, err := filepath.EvalSymlinks(work)
	check(err)
	require(strings.EqualFold(actual, want) && strings.HasPrefix(filepath.Base(work), "run-"), "not a probe run")
	target := filepath.Join(work, "app", "orbit.exe")
	candidate := filepath.Join(work, "candidate", "orbit.exe")
	for _, path := range []string{target, candidate, os.TempDir()} {
		resolved, e := filepath.EvalSymlinks(path)
		check(e)
		require(strings.EqualFold(resolved, path) && strings.HasPrefix(strings.ToLower(path), strings.ToLower(work+string(os.PathSeparator))), "non-private path")
	}
	require(digest(target) == oldHash && digest(candidate) == newHash && oldHash != newHash, "unexpected starting binary")
	sums, err := os.ReadFile(filepath.Join(work, "sums.txt"))
	check(err)
	var requests atomic.Int32
	if mode == "mutex" {
		// Keep the Windows mutex on the owning thread. A separate probe
		// process must hit the OS lock, not the in-process heldNames map.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		lock, e := instance.AcquireUpdate(target)
		check(e)
		defer lock.Release()
		child := exec.Command(self, "contended", version, oldHash, newHash)
		child.Dir = cwd
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		check(child.Run())
		return
	}
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		require(r.Header.Get("Authorization") == "", "unexpected credentials")
		switch r.URL.Path {
		case "/repos/Aiys-explore/orbit/releases":
			if mode == "offline" {
				w.WriteHeader(503)
				return
			}
			base := "http://" + r.Host + "/"
			json.NewEncoder(w).Encode([]update.Release{{Tag: "v" + version, Assets: []update.Asset{
				{Name: "orbit.exe", DownloadURL: base + "orbit.exe"},
				{Name: "SHA256SUMS.txt", DownloadURL: base + "SHA256SUMS.txt"},
			}}})
		case "/SHA256SUMS.txt":
			if mode == "bad-hash" {
				fmt.Fprintln(w, oldHash, " orbit.exe")
				return
			}
			w.Write(sums)
		case "/orbit.exe":
			if mode == "interrupted" {
				w.Header().Set("Content-Length", "16384")
				w.Write([]byte("truncated"))
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeFile(w, r, candidate)
		default:
			http.NotFound(w, r)
		}
	}))
	defer feed.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opts := update.PrepareOptions{ExePath: target, Current: "0.1.3", Client: &update.Client{APIBase: feed.URL, HTTP: feed.Client()}}
	switch mode {
	case "pending":
		opts.Activity.PendingApprovals = 1
	case "busy":
		opts.Activity = update.InspectDisk(filepath.Join(work, "busy-state.json"), filepath.Join(work, "busy-tasks.json"))
		require(opts.Activity.ActiveTasks == 1 && opts.Activity.InFlightDeliveries == 1, "activity inspection")
	}
	p, err := update.Prepare(ctx, opts)
	defer update.CleanupPrepared(p)
	expected := map[string]string{"offline": "HTTP 503", "bad-hash": "SHA-256", "interrupted": "unexpected EOF", "pending": "待审批", "busy": "进行中的消息投递"}
	if reason, negative := expected[mode]; negative {
		if mode == "pending" || mode == "busy" {
			require(requests.Load() == 0, "activity guards contacted release feed")
		}
		require(p == nil && err != nil && strings.Contains(err.Error(), reason), fmt.Sprintf("%s: unexpected prepare result %v", mode, err))
		fmt.Println(err)
		return
	}
	check(err)
	require(p != nil && p.Check.UpdateAvailable && p.Check.Latest == version && digest(p.Staged) == newHash && digest(target) == oldHash, "prepare did not isolate candidate")
	switch mode {
	case "contended":
		err = update.Finish(update.FinishOptions{Target: target, Staged: p.Staged})
		require(err != nil && strings.Contains(err.Error(), "无法获取更新锁") && strings.Contains(err.Error(), instance.ErrAlreadyRunning.Error()), fmt.Sprintf("missing cross-process update lock: %v", err))
		fmt.Println(err)
	case "pid-timeout":
		// Only our own test process is queried. It cannot exit during Finish.
		err = update.Finish(update.FinishOptions{PID: os.Getpid(), Wait: 200 * time.Millisecond, Target: target, Staged: p.Staged})
		require(err != nil && strings.Contains(err.Error(), "退出超时"), fmt.Sprintf("missing PID guard: %v", err))
		fmt.Println(err)
	case "locked":
		// Deny both rename and the fallback copy. Exercise a real Win32
		// sharing violation after the old executable has been renamed.
		name, e := syscall.UTF16PtrFromString(p.Staged)
		check(e)
		handle, e := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
		check(e)
		_, err = update.Commit(target, p)
		check(syscall.CloseHandle(handle))
		require(err != nil && strings.Contains(err.Error(), "已回滚"), fmt.Sprintf("no placement rollback: %v", err))
		fmt.Println(err)
	case "restart":
		// Fault injection after verification. Invalid PE cannot start a
		// process. Finish must restore the old image on CreateProcess failure.
		check(os.WriteFile(p.Staged, []byte("invalid test image"), 0600))
		err = update.Finish(update.FinishOptions{Target: target, Staged: p.Staged, Restart: true, RestartArgs: []string{"version"}})
		require(err != nil && strings.Contains(err.Error(), "无法启动新版本") && strings.Contains(err.Error(), "已回滚"), fmt.Sprintf("no restart rollback: %v", err))
		fmt.Println(err)
	case "rollback", "commit":
		backup, err := update.Commit(target, p)
		check(err)
		require(digest(target) == newHash && digest(update.OldPath(target)) == oldHash, "incorrect swap or backup")
		if mode == "rollback" {
			check(backup.Rollback())
		}
		fmt.Println("verified swap", newHash, "backup", oldHash)
	default:
		panic("unknown scenario")
	}
}
