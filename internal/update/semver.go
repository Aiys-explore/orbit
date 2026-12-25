package update

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Version is a parsed Orbit version. Dev builds use Dev=true and sort before
// any numbered release.
type Version struct {
	Raw        string
	Major      int
	Minor      int
	Patch      int
	Prerelease []string
	Dev        bool
}

// ParseVersion parses versions such as "0.1.3", "v0.2.0-rc.1" or "dev".
func ParseVersion(raw string) (Version, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "dev") {
		return Version{Raw: "dev", Dev: true}, nil
	}
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" {
		return Version{}, fmt.Errorf("无效版本号: %s", raw)
	}
	core, pre, _ := strings.Cut(s, "+")
	_ = pre
	core, prerelease, hasPre := strings.Cut(core, "-")
	parts := strings.Split(core, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return Version{}, fmt.Errorf("无效版本号: %s", raw)
	}
	nums := [3]int{}
	for i, p := range parts {
		if p == "" || !isDigits(p) {
			return Version{}, fmt.Errorf("无效版本号: %s", raw)
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, fmt.Errorf("无效版本号: %s", raw)
		}
		nums[i] = n
	}
	v := Version{Raw: s, Major: nums[0], Minor: nums[1], Patch: nums[2]}
	if hasPre {
		if prerelease == "" {
			return Version{}, fmt.Errorf("无效版本号: %s", raw)
		}
		v.Prerelease = strings.Split(prerelease, ".")
		for _, id := range v.Prerelease {
			if id == "" {
				return Version{}, fmt.Errorf("无效版本号: %s", raw)
			}
		}
	}
	return v, nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}

// CompareVersions returns -1 if a<b, 0 if equal, 1 if a>b.
func CompareVersions(a, b string) (int, error) {
	va, err := ParseVersion(a)
	if err != nil {
		return 0, err
	}
	vb, err := ParseVersion(b)
	if err != nil {
		return 0, err
	}
	return compareParsed(va, vb), nil
}

func compareParsed(a, b Version) int {
	if a.Dev && b.Dev {
		return 0
	}
	if a.Dev {
		return -1
	}
	if b.Dev {
		return 1
	}
	if a.Major != b.Major {
		return cmpInt(a.Major, b.Major)
	}
	if a.Minor != b.Minor {
		return cmpInt(a.Minor, b.Minor)
	}
	if a.Patch != b.Patch {
		return cmpInt(a.Patch, b.Patch)
	}
	return comparePrerelease(a.Prerelease, b.Prerelease)
}

func comparePrerelease(a, b []string) int {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	// A stable release is newer than any prerelease of the same core.
	if len(a) == 0 {
		return 1
	}
	if len(b) == 0 {
		return -1
	}
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if c := comparePreID(a[i], b[i]); c != 0 {
			return c
		}
	}
	return cmpInt(len(a), len(b))
}

func comparePreID(a, b string) int {
	aNum, aIsNum := atoiIfDigits(a)
	bNum, bIsNum := atoiIfDigits(b)
	switch {
	case aIsNum && bIsNum:
		return cmpInt(aNum, bNum)
	case aIsNum:
		return -1
	case bIsNum:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func atoiIfDigits(s string) (int, bool) {
	if !isDigits(s) {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// IsNewer reports whether candidate is a newer version than current.
func IsNewer(current, candidate string) (bool, error) {
	c, err := CompareVersions(candidate, current)
	if err != nil {
		return false, err
	}
	return c > 0, nil
}
