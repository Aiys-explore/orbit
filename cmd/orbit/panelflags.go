package main

import (
	"orbit/internal/config"
	"orbit/internal/webview2"
)

// panelEdgeFlags keep the WebView2 browser process and the Edge fallback
// window lean: no hidden component-extension background pages, background
// networking, updates, sync, extensions or GPU process beyond what the local
// page needs.
var panelEdgeFlags = []string{
	"--disable-component-extensions-with-background-pages",
	"--disable-background-networking",
	"--disable-component-update",
	"--disable-sync",
	"--disable-default-apps",
	"--disable-extensions",
	"--no-service-autorun",
	"--disable-gpu",
}

func newChildHost() *webview2.Host { return webview2.New(config.DataDir(), panelEdgeFlags) }
