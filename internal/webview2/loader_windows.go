//go:build windows

package webview2

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
)

// WebView2Loader.dll is Microsoft's x64 loader from the WebView2 SDK. It
// discovers the installed Evergreen runtime and exports
// CreateCoreWebView2EnvironmentWithOptions. It is extracted to the Orbit data
// directory on first use so Orbit stays a single executable.
//
//go:embed WebView2Loader.dll
var loaderDLL []byte

var (
	loaderMu   sync.Mutex
	loaderProc = map[string]*syscall.Proc{}
)

func supportedPanelArch(goarch string) bool {
	return runtime.GOOS == "windows" && goarch == "amd64"
}

func loaderPath(dataDir string) (string, error) {
	if len(loaderDLL) == 0 {
		return "", errors.New("内嵌的 WebView2Loader.dll 为空")
	}
	if dataDir == "" {
		return "", errors.New("WebView2 数据目录为空")
	}
	path := filepath.Join(dataDir, "WebView2Loader.dll")
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, loaderDLL) {
		return path, nil
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, loaderDLL, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		// Another Orbit process may already have extracted the file; use it.
		if _, statErr := os.Stat(path); statErr != nil {
			return "", err
		}
	}
	return path, nil
}

// createEnvironmentProc returns CreateCoreWebView2EnvironmentWithOptions.
func createEnvironmentProc(dataDir string) (*syscall.Proc, error) {
	if !supportedPanelArch(runtime.GOARCH) {
		return nil, fmt.Errorf("WebView2 面板仅支持 windows/amd64（当前 %s/%s）", runtime.GOOS, runtime.GOARCH)
	}
	path, err := loaderPath(dataDir)
	if err != nil {
		return nil, err
	}
	loaderMu.Lock()
	defer loaderMu.Unlock()
	if p := loaderProc[path]; p != nil {
		return p, nil
	}
	dll, err := syscall.LoadDLL(path)
	if err != nil {
		return nil, fmt.Errorf("加载 WebView2Loader.dll 失败: %w", err)
	}
	p, err := dll.FindProc("CreateCoreWebView2EnvironmentWithOptions")
	if err != nil {
		return nil, fmt.Errorf("WebView2Loader.dll 缺少入口: %w", err)
	}
	// Keep the DLL loaded for the life of the process; the DACL on the data
	// directory is private to the user.
	loaderProc[path] = p
	return p, nil
}
