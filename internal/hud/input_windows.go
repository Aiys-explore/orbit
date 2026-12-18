//go:build windows

package hud

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"
	"unsafe"
)

var (
	procRegisterRawInputDevices = user32DLL.NewProc("RegisterRawInputDevices")
	procGetRawInputData         = user32DLL.NewProc("GetRawInputData")
)

const (
	wmInput = 0x00FF

	ridInput        = 0x10000003
	ridTypeMouse    = 0
	ridDevRemove    = 0x00000001
	ridDevInputSink = 0x00000100

	riMouseWheel = 0x0400
)

type rawInputDevice struct {
	UsagePage uint16
	Usage     uint16
	Flags     uint32
	Target    uintptr
}

type rawInputHeader struct {
	Type   uint32
	Size   uint32
	Device uintptr
	WParam uintptr
}

// setWheelCapture subscribes to mouse wheel input while the pointer rests on
// the capsule. The HUD never takes focus, so WM_MOUSEWHEEL would otherwise go
// to another window; RIDEV_INPUTSINK delivers WM_INPUT regardless of focus.
func (h *hudWindow) setWheelCapture(on bool, now time.Time) {
	if h.hwnd == 0 || h.rawRegistered == on {
		return
	}
	if !on {
		dev := rawInputDevice{UsagePage: 1, Usage: 2, Flags: ridDevRemove}
		procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&dev)), 1,
			uintptr(unsafe.Sizeof(dev)))
		h.rawRegistered = false
		return
	}
	if !h.rawRetryAfter.IsZero() && now.Before(h.rawRetryAfter) {
		return
	}
	dev := rawInputDevice{UsagePage: 1, Usage: 2, Flags: ridDevInputSink, Target: h.hwnd}
	ok, _, _ := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&dev)), 1,
		uintptr(unsafe.Sizeof(dev)))
	if ok != 0 {
		h.rawRegistered = true
		h.rawRetryAfter = time.Time{}
	} else {
		h.rawRetryAfter = now.Add(time.Second)
	}
}

// onRawInput extracts mouse wheel deltas from a WM_INPUT message.
func (h *hudWindow) onRawInput(lParam uintptr, now time.Time) {
	hdrSize := uint32(unsafe.Sizeof(rawInputHeader{}))
	var size uint32
	r, _, _ := procGetRawInputData.Call(lParam, ridInput, 0,
		uintptr(unsafe.Pointer(&size)), uintptr(hdrSize))
	if uint32(r) == ^uint32(0) || size < hdrSize+8 || size > 1024 {
		return
	}
	buf := make([]byte, size)
	r, _, _ = procGetRawInputData.Call(lParam, ridInput,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), uintptr(hdrSize))
	if uint32(r) == ^uint32(0) || int(r) < int(hdrSize)+8 {
		return
	}
	if binary.LittleEndian.Uint32(buf[0:4]) != ridTypeMouse {
		return
	}
	base := int(hdrSize)
	buttonFlags := binary.LittleEndian.Uint16(buf[base+4 : base+6])
	if buttonFlags&riMouseWheel == 0 {
		return
	}
	delta := int(int16(binary.LittleEndian.Uint16(buf[base+6 : base+8])))
	if delta == 0 {
		return
	}
	h.handleWheel(delta, now)
}

func (h *hudWindow) handleWheel(delta int, now time.Time) {
	if !h.overCapsule || h.dragging || h.inMenu {
		return
	}
	next := scaleAfterWheel(h.dock.Scale, delta)
	if next == h.dock.Scale {
		return
	}
	h.dock.Scale = next
	_ = SaveDock(h.opts.ConfigPath, h.dock)
	h.rebuildLayout()
	h.setFlash(fmt.Sprintf("胶囊大小 %d%%", int(math.Round(next*100))), false, now)
	h.tick(now)
}
