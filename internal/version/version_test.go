package version

import "testing"

func TestStringFallbackAndTrim(t *testing.T) {
	orig := Version
	t.Cleanup(func() { Version = orig })

	Version = "dev"
	if got := String(); got != "dev" {
		t.Fatalf("default String() = %q", got)
	}

	Version = "  v0.1.4  "
	if got := String(); got != "0.1.4" {
		t.Fatalf("trimmed String() = %q", got)
	}

	Version = "   "
	if got := String(); got != "dev" {
		t.Fatalf("blank String() = %q", got)
	}
}
