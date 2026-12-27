//go:build windows && orbit_native

package webview2

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestNativeWebView uses a synthetic loopback-only page. Its JS acknowledgement
// complements the actual executable's external HWND and job-object checks.
func TestNativeWebView(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	tid, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	desk, _, _ := user32.NewProc("GetThreadDesktop").Call(tid)
	var name [128]uint16
	var size uint32
	user32.NewProc("GetUserObjectInformationW").Call(desk, 2, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&size)))
	if s := syscall.UTF16ToString(name[:]); !strings.HasPrefix(s, "OrbitNative") || s != os.Getenv("ORBIT_TEST_DESKTOP") {
		t.Fatal("private test desktop required")
	}
	// The loader remains mapped for this process's lifetime. The parent
	// owns the private profile and removes it after this test process exits.
	dir := os.Getenv("ORBIT_DATA_DIR")
	if dir == "" || dir != os.TempDir() {
		t.Fatal("dedicated test profile required")
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(dir, "webview-profile"))
	ack := make(chan string, 32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loaded" {
			ack <- r.URL.RawQuery
			w.WriteHeader(204)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, `<!doctype html><title>Local probe</title><script>onload=()=>fetch('/loaded'+location.search)</script>`)
	}))
	defer srv.Close()
	if !strings.HasPrefix(srv.URL, "http://127.0.0.1:") {
		t.Fatal("IPv4 loopback required")
	}
	host := New(dir, []string{"--disable-background-networking", "--disable-gpu", "--disable-component-update", "--disable-sync", "--disable-extensions"})
	defer host.Close()
	for i := 1; i <= 30; i++ {
		q := fmt.Sprintf("cycle=%d", i)
		results := make(chan error, 4)
		for range 4 {
			go func() { results <- host.Open(srv.URL + "/?" + q) }()
		}
		for range 4 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		select {
		case got := <-ack:
			if got != q {
				t.Fatal("duplicate or stale navigation")
			}
		case <-time.After(4 * time.Second):
			t.Fatal("missing JS acknowledgement")
		}
		host.mu.Lock()
		s := host.cur
		host.mu.Unlock()
		if s == nil || s.getHWND() == 0 {
			t.Fatal("no HWND")
		}
		if i < 30 {
			s.postClose()
		} else {
			host.Close()
		}
		select {
		case <-s.done:
		case <-time.After(time.Second):
			t.Fatal("teardown timed out")
		}
		handlerMu.Lock()
		count := len(handlerMap)
		handlerMu.Unlock()
		if count != 0 || s.getHWND() != 0 || s.env != nil || s.ctl != nil || s.core != nil {
			t.Fatalf("cycle %d: surviving handlers=%d", i, count)
		}
		t.Logf("cycle=%d JS ack; HWND=0 handlers=0 controller/core/environment released", i)
	}
	addr := srv.Listener.Addr().String()
	srv.Close()
	if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("port still listening")
	}
}
