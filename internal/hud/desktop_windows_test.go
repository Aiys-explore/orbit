package hud

import (
	"context"
	"testing"
	"time"
)

func TestMonitorAndControls(t *testing.T) {
	h := hudWindow{displays: []monitor{{Screen: Screen{ID: "first"}, primary: true}, {Screen: Screen{ID: "left"}, bounds: rect{-1920, 0, 0, 1080}, work: Rect{-1920, 0, 1920, 1040}}}, dock: DefaultDock()}
	h.dragMonitor(point{-10, 32})
	if h.dock.Monitor != "left" || h.work.X != -1920 || selectMonitor(h.displays, "gone").ID != "first" {
		t.Fatal("wrong monitor")
	}
	if !covers(rect{-1920, 0, 0, 1080}, h.displays[1].bounds) || covers(rect{0, 0, 1920, 1080}, h.displays[1].bounds) {
		t.Fatal("wrong fullscreen")
	}
	c := NewController()
	h.opts.Control = c
	mode := "float"
	done := make(chan error, 1)
	go func() { _, err := c.Update(context.Background(), Patch{Mode: &mode}); done <- err }()
	for {
		h.controlTick(time.Now())
		select {
		case err := <-done:
			if err != nil || h.dock.Mode != "float" || h.dock.Monitor != "left" {
				t.Fatal(err, h.dock)
			}
			return
		default:
			time.Sleep(time.Millisecond)
		}
	}
}
func TestRealDisplayEnumeration(t *testing.T) {
	l := monitors()
	if len(l) < 1 || selectMonitor(l, "").work.W <= 0 {
		t.Fatal(l)
	}
	t.Logf("display count %d", len(l))
}
