//go:build windows

package webview2

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Minimal hand-written COM plumbing for the WebView2 Win32 API. Only the
// IUnknown methods and the two creation-completed handler Invoke methods are
// needed; everything else is called through vtable slots read from the
// runtime's own interface pointers.

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	iidUnknown = guid{0x00000000, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	// ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler
	iidEnvCompleted = guid{0x4E8A3389, 0xC9D8, 0x4BD2, [8]byte{0xB6, 0xB5, 0x12, 0x4F, 0xEE, 0x6C, 0xC1, 0x4D}}
	// ICoreWebView2CreateCoreWebView2ControllerCompletedHandler
	iidCtlCompleted = guid{0x6C4819F3, 0xC9B7, 0x4260, [8]byte{0x81, 0x27, 0xC9, 0xF5, 0xBD, 0xE7, 0xF6, 0x8C}}
)

const (
	hrOK                    uintptr = 0
	hrFalse                 uintptr = 1
	hrNoInterface           uintptr = 0x80004002
	hrPointer               uintptr = 0x80004003
	hrInvalidArgument       uintptr = 0x80070057
	coinitApartmentThreaded uintptr = 0x2
)

func hresultFailed(r uintptr) bool { return int32(uint32(r)) < 0 }

func guidEqual(a, b guid) bool {
	return a.Data1 == b.Data1 && a.Data2 == b.Data2 && a.Data3 == b.Data3 && a.Data4 == b.Data4
}

// ptrAt reinterprets a uintptr argument received from native code as a pointer
// without converting an integer directly to unsafe.Pointer.
func ptrAt(u uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&u))
}

// slotCall invokes vtable[slot](obj, args...).
func comCall(obj unsafe.Pointer, slot int, args ...uintptr) uintptr {
	if obj == nil {
		return hrPointer
	}
	vtbl := *(*uintptr)(obj)
	fn := *(*uintptr)(ptrAt(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, 1, len(args)+1)
	callArgs[0] = uintptr(obj)
	callArgs = append(callArgs, args...)
	r, _, _ := syscall.SyscallN(fn, callArgs...)
	runtime.KeepAlive(obj)
	return r
}

func comAddRef(obj unsafe.Pointer) {
	if obj != nil {
		comCall(obj, 1)
		runtime.KeepAlive(obj)
	}
}

func comRelease(obj unsafe.Pointer) {
	if obj != nil {
		comCall(obj, 2)
		runtime.KeepAlive(obj)
	}
}

// comHandler implements IUnknown for one of WebView2's async completion
// handlers. Its first word is the vtable pointer, which is exactly what COM
// expects at the address passed as `this`.
type comHandler struct {
	vtbl    unsafe.Pointer
	refs    int32
	kind    handlerKind
	session *session
}

type handlerKind uint8

const (
	handlerEnv handlerKind = iota
	handlerCtl
)

var (
	handlerMu  sync.Mutex
	handlerMap = map[uintptr]*comHandler{}

	envHandlerVtable [4]uintptr
	ctlHandlerVtable [4]uintptr
)

func init() {
	envHandlerVtable = [4]uintptr{
		syscall.NewCallback(cbQueryInterface),
		syscall.NewCallback(cbAddRef),
		syscall.NewCallback(cbRelease),
		syscall.NewCallback(cbEnvInvoke),
	}
	ctlHandlerVtable = [4]uintptr{
		syscall.NewCallback(cbQueryInterface),
		syscall.NewCallback(cbAddRef),
		syscall.NewCallback(cbRelease),
		syscall.NewCallback(cbCtlInvoke),
	}
}

func newHandler(kind handlerKind, s *session) *comHandler {
	h := &comHandler{refs: 1, kind: kind, session: s}
	if kind == handlerEnv {
		h.vtbl = unsafe.Pointer(&envHandlerVtable[0])
	} else {
		h.vtbl = unsafe.Pointer(&ctlHandlerVtable[0])
	}
	// Keep the Go object reachable until the last COM Release, including
	// releases that occur after Invoke or after the parent window closes.
	this := uintptr(unsafe.Pointer(h))
	handlerMu.Lock()
	handlerMap[this] = h
	handlerMu.Unlock()
	return h
}

func lookupHandler(this uintptr) *comHandler {
	handlerMu.Lock()
	h := handlerMap[this]
	handlerMu.Unlock()
	return h
}

func cbQueryInterface(this, riid, ppv uintptr) uintptr {
	h := lookupHandler(this)
	if h == nil || ppv == 0 {
		return hrNoInterface
	}
	if riid != 0 {
		got := *(*guid)(ptrAt(riid))
		want := iidEnvCompleted
		if h.kind == handlerCtl {
			want = iidCtlCompleted
		}
		if !guidEqual(got, iidUnknown) && !guidEqual(got, want) {
			*(*uintptr)(ptrAt(ppv)) = 0
			return hrNoInterface
		}
	}
	atomic.AddInt32(&h.refs, 1)
	*(*uintptr)(ptrAt(ppv)) = this
	return hrOK
}

func cbAddRef(this uintptr) uintptr {
	h := lookupHandler(this)
	if h == nil {
		return 0
	}
	return uintptr(uint32(atomic.AddInt32(&h.refs, 1)))
}

func cbRelease(this uintptr) uintptr {
	h := lookupHandler(this)
	if h == nil {
		return 0
	}
	n := atomic.AddInt32(&h.refs, -1)
	if n == 0 {
		handlerMu.Lock()
		delete(handlerMap, this)
		handlerMu.Unlock()
	}
	return uintptr(uint32(n))
}

func cbEnvInvoke(this, hr, env uintptr) uintptr {
	if h := lookupHandler(this); h != nil && h.session != nil {
		h.session.handleEnvironment(int32(uint32(hr)), ptrAt(env))
	}
	return hrOK
}

func cbCtlInvoke(this, hr, ctl uintptr) uintptr {
	if h := lookupHandler(this); h != nil && h.session != nil {
		h.session.handleController(int32(uint32(hr)), ptrAt(ctl))
	}
	return hrOK
}

// strArg returns a UTF-16 argument for a COM call and a handle that keeps the
// underlying Go memory alive until runtime.KeepAlive(keep).
func strArg(s string) (uintptr, *uint16, error) {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return 0, nil, err
	}
	return uintptr(unsafe.Pointer(p)), p, nil
}
