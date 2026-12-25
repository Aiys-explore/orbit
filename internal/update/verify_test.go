package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSHA256SUMSAndVerify(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orbit.exe")
	if err := os.WriteFile(path, []byte("orbit-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := FileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(sum + "  orbit.exe\n" + strings.Repeat("a", 64) + " *orbit-uninstall.exe\n")
	sums, err := ParseSHA256SUMS(body)
	if err != nil {
		t.Fatal(err)
	}
	if sums["orbit.exe"] != sum {
		t.Fatalf("orbit.exe sum = %s, want %s", sums["orbit.exe"], sum)
	}
	if sums["orbit-uninstall.exe"] != strings.Repeat("a", 64) {
		t.Fatalf("star form not parsed: %+v", sums)
	}
	if err := DefaultVerifier().Verify(Artifact{Name: "orbit.exe", Path: path}, body); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestSHA256VerifierRejectsMismatchAndMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orbit.exe")
	if err := os.WriteFile(path, []byte("orbit-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := []byte(strings.Repeat("b", 64) + "  orbit.exe\n")
	if err := (SHA256Verifier{}).Verify(Artifact{Name: "orbit.exe", Path: path}, bad); err == nil {
		t.Fatal("expected mismatch error")
	}
	if err := (SHA256Verifier{}).Verify(Artifact{Name: "missing.exe", Path: path}, bad); err == nil {
		t.Fatal("expected missing name error")
	}
}

func TestChainVerifierRunsInOrder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orbit.exe")
	if err := os.WriteFile(path, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := FileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(sum + "  orbit.exe\n")
	called := 0
	chain := ChainVerifier{
		SHA256Verifier{},
		verifierFunc(func(Artifact, []byte) error {
			called++
			return nil
		}),
	}
	if err := chain.Verify(Artifact{Name: "orbit.exe", Path: path}, body); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("second verifier called %d times", called)
	}
}

type verifierFunc func(Artifact, []byte) error

func (f verifierFunc) Verify(a Artifact, sums []byte) error { return f(a, sums) }
