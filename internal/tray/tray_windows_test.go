//go:build windows

package tray

import (
	"testing"
	"time"
)

func TestRunAndQuit(t *testing.T) {
	exited := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- Run(Options{
			Tooltip: "Orbit Test",
			OnOpen:  func() {},
			OnExit:  func() { close(exited) },
		})
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		stateMu.Lock()
		h := stateHWND
		stateMu.Unlock()
		if h != 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("tray window was not created")
		}
		time.Sleep(10 * time.Millisecond)
	}
	Quit()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("tray message loop did not exit")
	}
	select {
	case <-exited:
	default:
		t.Fatal("OnExit was not called")
	}
}
