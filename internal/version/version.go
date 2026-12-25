// Package version holds Orbit's build version. Release builds inject the
// value with:
//
//	-ldflags "-X orbit/internal/version.Version=0.1.4"
//
// Uninjected builds report "dev".
package version

import "strings"

// Version is the Orbit version string. Override it at link time; a blank
// value falls back to "dev".
var Version = "dev"

// String returns the normalized version without a leading "v".
func String() string {
	v := strings.TrimSpace(Version)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if v == "" {
		return "dev"
	}
	return v
}
