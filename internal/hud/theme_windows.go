//go:build windows

package hud

import (
	"syscall"
	"unsafe"
)

var (
	advapi32DLL      = syscall.NewLazyDLL("advapi32.dll")
	procRegGetValueW = advapi32DLL.NewProc("RegGetValueW")
)

const rrRtRegDword = 0x00000010

// systemPrefersLight reports whether Windows is configured for the light app
// theme (Settings > Personalization > Colors > Choose your default app mode).
func systemPrefersLight() bool {
	if procRegGetValueW.Find() != nil {
		return false
	}
	subKey, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	valueName, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
	var data uint32
	size := uint32(unsafe.Sizeof(data))
	r, _, _ := procRegGetValueW.Call(
		uintptr(syscall.HKEY_CURRENT_USER),
		uintptr(unsafe.Pointer(subKey)),
		uintptr(unsafe.Pointer(valueName)),
		rrRtRegDword,
		0,
		uintptr(unsafe.Pointer(&data)),
		uintptr(unsafe.Pointer(&size)),
	)
	if r != 0 {
		return false
	}
	return data != 0
}

func themeCommand(key string) uintptr {
	switch normalizeTheme(key) {
	case ThemeDark:
		return cmdThemeDark
	case ThemeLight:
		return cmdThemeLight
	case ThemeWarm:
		return cmdThemeWarm
	default:
		return cmdThemeSystem
	}
}

func themeKeyForCommand(cmd uintptr) (string, bool) {
	switch cmd {
	case cmdThemeSystem:
		return ThemeSystem, true
	case cmdThemeDark:
		return ThemeDark, true
	case cmdThemeLight:
		return ThemeLight, true
	case cmdThemeWarm:
		return ThemeWarm, true
	}
	return "", false
}
