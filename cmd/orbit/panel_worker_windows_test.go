package main

import (
	"io"
	"testing"
	"time"
)

// Hold an acknowledgement across a burst of requests. They must leave
// exactly one pending request, even if the previous opener was successful.
func TestPendingPanelOpen(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	c := &panelChild{input: w, ready: make(chan struct{}, 1), done: make(chan struct{})}
	defer w.Close()
	h := panelSupervisor{child: c}
	result := make(chan error, 1)
	go func() { result <- h.Open() }()
	request := func() {
		t.Helper()
		read := make(chan bool, 1)
		go func() { var b [1]byte; _, err := io.ReadFull(r, b[:]); read <- err == nil && b[0] == 1 }()
		select {
		case ok := <-read:
			if !ok {
				t.Fatal("invalid request")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("open dropped")
		}
	}
	request()
	for i := 0; i < 20; i++ {
		if err := h.Open(); err != nil {
			t.Fatal(err)
		}
	}
	c.ready <- struct{}{}
	request()
	c.ready <- struct{}{}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("duplicate focus")
	}
	close(c.done)
	h.Close()
	if err := h.Open(); err != nil || h.opening || h.pending {
		t.Fatal("reopened after shutdown")
	}
}
