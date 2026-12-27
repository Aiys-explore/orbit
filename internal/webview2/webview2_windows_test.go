//go:build windows

package webview2

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestEmbeddedLoaderAndExtraction(t *testing.T) {
	if len(loaderDLL) < 100000 {
		t.Fatalf("embedded loader too small: %d", len(loaderDLL))
	}
	if !bytes.HasPrefix(loaderDLL, []byte("MZ")) {
		t.Fatal("embedded loader is not a PE file")
	}
	dir := t.TempDir()
	path, err := loaderPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, loaderDLL) {
		t.Fatal("extracted loader differs from embedded bytes")
	}
	if err := os.WriteFile(path, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loaderPath(dir); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(filepath.Clean(path))
	if !bytes.Equal(got, loaderDLL) {
		t.Fatal("stale loader was not replaced")
	}
}

func TestSupportedPanelArch(t *testing.T) {
	if !supportedPanelArch("amd64") {
		t.Fatal("windows/amd64 should be supported")
	}
	for _, arch := range []string{"386", "arm64"} {
		if supportedPanelArch(arch) {
			t.Fatalf("windows/%s must fall back to Edge", arch)
		}
	}
}

func TestHandlerQueryInterfaceAndRefcount(t *testing.T) {
	h := newHandler(handlerEnv, nil)
	this := uintptr(unsafe.Pointer(h))
	var out uintptr
	if r := cbQueryInterface(this, uintptr(unsafe.Pointer(&iidEnvCompleted)), uintptr(unsafe.Pointer(&out))); r != hrOK || out != this {
		t.Fatalf("QI handler IID = %#x out=%#x", r, out)
	}
	if r := cbQueryInterface(this, uintptr(unsafe.Pointer(&iidUnknown)), uintptr(unsafe.Pointer(&out))); r != hrOK || out != this {
		t.Fatalf("QI IUnknown = %#x out=%#x", r, out)
	}
	other := guid{Data1: 0x12345678}
	if r := cbQueryInterface(this, uintptr(unsafe.Pointer(&other)), uintptr(unsafe.Pointer(&out))); r != hrNoInterface {
		t.Fatalf("QI other = %#x, want E_NOINTERFACE", r)
	}
	if n := cbAddRef(this); n != 4 {
		t.Fatalf("AddRef = %d, want 4", n)
	}
	if n := cbRelease(this); n != 3 {
		t.Fatalf("Release = %d, want 3", n)
	}
	for remaining := 2; remaining >= 0; remaining-- {
		if n := cbRelease(this); n != uintptr(remaining) {
			t.Fatalf("refs=%d, want %d", n, remaining)
		}
	}
	if lookupHandler(this) != nil || cbAddRef(this) != 0 {
		t.Fatal("retained callback after final release")
	}
}

func TestCloseBeforeWindowCreated(t *testing.T) {
	s := newSession("", "", nil)
	s.postClose()
	if s.setHWND(42) || s.getHWND() != 0 || !s.isClosed() {
		t.Fatal("a close during initialization must prevent later publication")
	}
}

func TestHResultAndGuid(t *testing.T) {
	if hresultFailed(0) || hresultFailed(1) {
		t.Fatal("success HRESULT misclassified")
	}
	if !hresultFailed(0x80004002) {
		t.Fatal("failure HRESULT misclassified")
	}
	if !guidEqual(iidUnknown, iidUnknown) || guidEqual(iidUnknown, iidEnvCompleted) {
		t.Fatal("guid equality wrong")
	}
}
