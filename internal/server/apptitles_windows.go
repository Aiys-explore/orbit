//go:build windows

package server

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	sqliteOpenReadOnly  = 0x00000001
	sqliteOpenNoMutex   = 0x00008000
	sqliteRow           = 100
	sqliteDone          = 101
	sqliteBusyTimeoutMs = 1500
)

var (
	sqlite3DLL         = syscall.NewLazyDLL("winsqlite3.dll")
	sqlite3OpenV2      = sqlite3DLL.NewProc("sqlite3_open_v2")
	sqlite3Close       = sqlite3DLL.NewProc("sqlite3_close")
	sqlite3PrepareV2   = sqlite3DLL.NewProc("sqlite3_prepare_v2")
	sqlite3Step        = sqlite3DLL.NewProc("sqlite3_step")
	sqlite3Finalize    = sqlite3DLL.NewProc("sqlite3_finalize")
	sqlite3ColumnText  = sqlite3DLL.NewProc("sqlite3_column_text")
	sqlite3ColumnBytes = sqlite3DLL.NewProc("sqlite3_column_bytes")
	sqlite3ErrMsg      = sqlite3DLL.NewProc("sqlite3_errmsg")
	sqlite3BusyTimeout = sqlite3DLL.NewProc("sqlite3_busy_timeout")
)

// sqliteRows runs a read-only query through Windows' built-in winsqlite3.dll
// and returns each row as text columns. It never writes to the database.
func sqliteRows(dbPath, query string, ncols int) ([][]string, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("empty sqlite path")
	}
	if _, err := os.Stat(dbPath); err != nil {
		return nil, err
	}
	if err := sqlite3DLL.Load(); err != nil {
		return nil, err
	}
	pathPtr, err := syscall.BytePtrFromString(dbPath)
	if err != nil {
		return nil, err
	}
	var db uintptr
	rc, _, _ := sqlite3OpenV2.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&db)),
		sqliteOpenReadOnly|sqliteOpenNoMutex,
		0,
	)
	if int(rc) != 0 {
		text := sqliteErrorText(db, int(rc))
		if db != 0 {
			_, _, _ = sqlite3Close.Call(db)
		}
		return nil, fmt.Errorf("open sqlite: %s", text)
	}
	defer func() { _, _, _ = sqlite3Close.Call(db) }()
	_, _, _ = sqlite3BusyTimeout.Call(db, sqliteBusyTimeoutMs)

	queryPtr, err := syscall.BytePtrFromString(query)
	if err != nil {
		return nil, err
	}
	var stmt uintptr
	rc, _, _ = sqlite3PrepareV2.Call(
		db,
		uintptr(unsafe.Pointer(queryPtr)),
		uintptr(len(query)),
		uintptr(unsafe.Pointer(&stmt)),
		0,
	)
	if int(rc) != 0 {
		return nil, fmt.Errorf("prepare sqlite: %s", sqliteErrorText(db, int(rc)))
	}
	defer func() { _, _, _ = sqlite3Finalize.Call(stmt) }()

	rows := make([][]string, 0, 64)
	for {
		rc, _, _ = sqlite3Step.Call(stmt)
		switch int(rc) {
		case sqliteRow:
			row := make([]string, ncols)
			for i := 0; i < ncols; i++ {
				p, _, _ := sqlite3ColumnText.Call(stmt, uintptr(i))
				if p == 0 {
					continue
				}
				text := (*byte)(uintptrToPointer(p))
				n, _, _ := sqlite3ColumnBytes.Call(stmt, uintptr(i))
				if n > 0 {
					row[i] = string(unsafe.Slice(text, int(n)))
				}
			}
			rows = append(rows, row)
		case sqliteDone:
			return rows, nil
		default:
			return nil, fmt.Errorf("step sqlite: %s", sqliteErrorText(db, int(rc)))
		}
	}
}

func sqliteErrorText(db uintptr, code int) string {
	if db != 0 {
		p, _, _ := sqlite3ErrMsg.Call(db)
		if s := sqliteCString(p); s != "" {
			return s
		}
	}
	return fmt.Sprintf("code %d", code)
}

func sqliteCString(p uintptr) string {
	if p == 0 {
		return ""
	}
	text := (*byte)(uintptrToPointer(p))
	var n int
	for *(*byte)(unsafe.Add(unsafe.Pointer(text), n)) != 0 {
		n++
	}
	if n == 0 {
		return ""
	}
	return string(unsafe.Slice(text, n))
}

// uintptrToPointer turns a pointer returned by a Windows DLL call back into a
// typed pointer. The value is not a Go pointer, so it cannot be written as a
// direct uintptr-to-unsafe.Pointer conversion that go vet accepts.
func uintptrToPointer(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}
