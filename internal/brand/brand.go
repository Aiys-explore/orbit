// Package brand embeds the Orbit application mark and Windows icon.
package brand

import _ "embed"

//go:embed logo.png
var logoPNG []byte

//go:embed orbit.ico
var iconICO []byte

// PNG returns the Orbit app mark (512x512 PNG, transparent background).
func PNG() []byte { return logoPNG }

// ICO returns the multi-size Windows icon used by the tray and shortcuts.
func ICO() []byte { return iconICO }
