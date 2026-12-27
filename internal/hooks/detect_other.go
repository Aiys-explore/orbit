//go:build !windows

package hooks

func localVolume(string) bool { return true }
func commandIn(dir, name string) bool {
	return hasMarker(dir, name, name+".exe", name+".cmd", name+".bat", name+".ps1")
}
