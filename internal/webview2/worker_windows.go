package webview2

// WindowDone signals teardown of this window, including its COM apartment.
// A worker never creates a replacement window in a closing process.
func (h *Host) WindowDone() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cur != nil {
		return h.cur.done
	}
	done := make(chan struct{})
	close(done)
	return done
}

func (h *Host) Focus() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur != nil && h.cur.postFocus()
}
