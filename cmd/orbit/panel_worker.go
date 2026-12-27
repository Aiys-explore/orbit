package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"orbit/internal/config"
)

// A stopped browser can leave a Process handle in the WebView2 host even
// after releasing the controller, environment and STA. Bound its lifetime to
// one window. The daemon keeps only the child's pipes and waits for exit.
type panelSupervisor struct {
	exe     string
	mu      sync.Mutex
	closed  bool
	opening bool
	pending bool
	child   *panelChild
}

type panelChild struct {
	cmd   *exec.Cmd
	input io.WriteCloser
	ready chan struct{}
	done  chan struct{}
}

func startPanelChild(exe string) (*panelChild, error) {
	cmd := exec.Command(exe, "__panel")
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	c := &panelChild{cmd: cmd, input: input, ready: make(chan struct{}, 1), done: make(chan struct{})}
	go func() {
		defer close(c.done)
		var b [1]byte
		for {
			if _, err := io.ReadFull(output, b[:]); err != nil || b[0] != 1 {
				break
			}
			select {
			case c.ready <- struct{}{}:
			default:
			}
		}
		_ = cmd.Wait()
	}()
	return c, nil
}

func (c *panelChild) stop() {
	_ = c.input.Close()
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
		_ = c.cmd.Process.Kill()
		<-c.done
	}
}

func (h *panelSupervisor) Open() (err error) {
	if runtime.GOOS != "windows" {
		return errors.New("WebView2 仅支持 Windows")
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	if h.opening {
		// If a previous focus request is in flight as the user closes the
		// window, a subsequent open must survive its late acknowledgement.
		h.pending = true
		h.mu.Unlock()
		return nil
	}
	h.opening = true
	for {
		h.pending = false
		h.mu.Unlock()
		err = h.openOrFocus()
		h.mu.Lock()
		if h.closed || err != nil || !h.pending {
			break
		}
	}
	h.opening = false
	if h.closed {
		err = nil
	}
	h.mu.Unlock()
	return err
}

func (h *panelSupervisor) openOrFocus() (err error) {
	for {
		h.mu.Lock()
		if h.closed {
			h.mu.Unlock()
			return nil
		}
		c := h.child
		if c != nil {
			select {
			case <-c.done:
				c = nil
			default:
			}
		}
		first := c == nil
		if first {
			c, err = startPanelChild(h.exe)
			h.child = c
		}
		h.mu.Unlock()
		if err != nil {
			return err
		}
		// One-byte requests and acknowledgements. No credentials in process
		// arguments, environment variables, log output, or the control pipe.
		if _, writeErr := c.input.Write([]byte{1}); writeErr == nil {
			select {
			case <-c.ready:
				return nil
			case <-c.done:
			case <-time.After(27 * time.Second):
				c.stop()
				return errors.New("工作台启动超时")
			}
		} else {
			c.stop()
		}
		if first {
			return errors.New("工作台未能启动")
		}
		// The old window was already closing when focus was requested.
	}
}

func (h *panelSupervisor) Close() {
	h.mu.Lock()
	h.closed = true
	c := h.child
	h.mu.Unlock()
	if c != nil {
		c.stop()
	}
}

// The worker can load only its own parent daemon's fixed IPv4 loopback
// endpoint. EOF means the parent closed or died, even on an abnormal exit.
func runPanelChild() int {
	var b [1]byte
	if _, err := io.ReadFull(os.Stdin, b[:]); err != nil || b[0] != 1 {
		return 2
	}
	info, err := config.ReadDaemonInfo()
	if err != nil || info.PID != os.Getppid() || info.Port < 1 || info.Port > 65535 || info.Token == "" || info.URL != fmt.Sprintf("http://127.0.0.1:%d", info.Port) {
		return 2
	}
	host := newChildHost()
	defer host.Close()
	if err := host.Open(info.URL + "/?token=" + info.Token); err != nil {
		return 1
	}
	done := host.WindowDone()
	requests := make(chan struct{})
	go func() {
		defer close(requests)
		var req [1]byte
		for {
			if _, err := io.ReadFull(os.Stdin, req[:]); err != nil || req[0] != 1 {
				return
			}
			select {
			case requests <- struct{}{}:
			case <-done:
				return
			}
		}
	}()
	for {
		if _, err := os.Stdout.Write([]byte{1}); err != nil {
			return 1
		}
		select {
		case <-done:
			return 0
		case _, ok := <-requests:
			if !ok || !host.Focus() {
				return 0
			}
		}
	}
}
