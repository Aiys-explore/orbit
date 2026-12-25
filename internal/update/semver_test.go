package update

import "testing"

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.3", "0.1.3", 0},
		{"v0.1.3", "0.1.3", 0},
		{"0.1.3", "0.1.4", -1},
		{"0.1.4", "0.1.3", 1},
		{"0.2.0", "0.1.9", 1},
		{"1.0.0", "0.9.9", 1},
		{"0.1.3", "0.1.3-rc.1", 1},
		{"0.1.3-rc.1", "0.1.3", -1},
		{"0.1.3-rc.1", "0.1.3-rc.2", -1},
		{"0.1.3-rc.2", "0.1.3-rc.10", -1},
		{"0.1.3-alpha", "0.1.3-beta", -1},
		{"dev", "0.1.3", -1},
		{"0.1.3", "dev", 1},
		{"dev", "dev", 0},
		{"0.1", "0.1.0", 0},
	}
	for _, tc := range cases {
		got, err := CompareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("CompareVersions(%q, %q): %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Fatalf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestParseVersionRejectsInvalid(t *testing.T) {
	for _, raw := range []string{"1.2.3.4", "1.x.0", "v", "1.2.3-", "abc"} {
		if _, err := ParseVersion(raw); err == nil {
			t.Fatalf("ParseVersion(%q) succeeded, want error", raw)
		}
	}
}

func TestIsNewer(t *testing.T) {
	ok, err := IsNewer("0.1.3", "0.1.4")
	if err != nil || !ok {
		t.Fatalf("IsNewer(0.1.3, 0.1.4) = %v, %v", ok, err)
	}
	ok, err = IsNewer("0.1.4", "0.1.4")
	if err != nil || ok {
		t.Fatalf("IsNewer equal = %v, %v", ok, err)
	}
	ok, err = IsNewer("dev", "0.1.3")
	if err != nil || !ok {
		t.Fatalf("dev should accept numbered release: %v, %v", ok, err)
	}
}
