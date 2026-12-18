package procchain

import (
	"os"
	"testing"
)

func TestParentsContainsImmediateParent(t *testing.T) {
	chain := Parents(os.Getpid())
	if len(chain) == 0 {
		t.Skip("process snapshot is unavailable in this environment")
	}
	ppid := os.Getppid()
	if ppid <= 0 {
		t.Skip("no parent process")
	}
	found := false
	for _, pid := range chain {
		if pid == ppid {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Parents(%d) = %v, want immediate parent %d", os.Getpid(), chain, ppid)
	}
	for _, pid := range chain {
		if pid <= 0 || pid == os.Getpid() {
			t.Fatalf("unexpected pid in chain: %v", chain)
		}
	}
}
