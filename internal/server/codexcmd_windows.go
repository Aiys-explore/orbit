//go:build windows

package server

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// cmdQuote quotes one argument for a cmd.exe command line. Batch files receive
// the raw command line rather than a parsed argv, so arguments with spaces or
// shell metacharacters are wrapped in double quotes and embedded quotes doubled.
func cmdQuote(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t&|<>^()%!,;=\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// batchCommand runs a .cmd/.bat script through cmd.exe. exec.Command's default
// Windows escaping targets CommandLineToArgvW programs and produces literal
// \" sequences that cmd.exe rejects ("is not recognized"), so build the
// canonical `cmd.exe /d /s /c ""script" args"` command line explicitly.
func batchCommand(ctx context.Context, path string, args []string) *exec.Cmd {
	var b strings.Builder
	b.WriteString(`cmd.exe /d /s /c ""`)
	b.WriteString(strings.ReplaceAll(path, `"`, `""`))
	b.WriteString(`"`)
	for _, a := range args {
		b.WriteByte(' ')
		b.WriteString(cmdQuote(a))
	}
	b.WriteString(`"`)
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: b.String()}
	return cmd
}

const (
	jobObjectExtendedLimitInformationClass = 9
	jobObjectLimitKillOnJobClose           = 0x2000
	processSetQuota                        = 0x0100
	processTerminate                       = 0x0001
	processQueryLimitedInformation         = 0x1000
)

var (
	codexKernel32                = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = codexKernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = codexKernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = codexKernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = codexKernel32.NewProc("TerminateJobObject")
)

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type jobObjectIOCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                jobObjectIOCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

func winCallError(name string, err error) error {
	if errno, ok := err.(syscall.Errno); ok && errno != 0 {
		return fmt.Errorf("%s: %w", name, errno)
	}
	return fmt.Errorf("%s failed", name)
}

func newKillOnCloseJob() (syscall.Handle, error) {
	handle, _, err := procCreateJobObjectW.Call(0, 0)
	if handle == 0 {
		return 0, winCallError("CreateJobObject", err)
	}
	info := jobObjectExtendedLimitInformation{}
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	ok, _, setErr := procSetInformationJobObject.Call(
		handle,
		jobObjectExtendedLimitInformationClass,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if ok == 0 {
		_ = syscall.CloseHandle(syscall.Handle(handle))
		return 0, winCallError("SetInformationJobObject", setErr)
	}
	return syscall.Handle(handle), nil
}

func assignProcessToJob(job syscall.Handle, proc *os.Process) error {
	handle, err := syscall.OpenProcess(processSetQuota|processTerminate|processQueryLimitedInformation, false, uint32(proc.Pid))
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(handle) }()
	ok, _, callErr := procAssignProcessToJobObject.Call(uintptr(job), uintptr(handle))
	if ok == 0 {
		return winCallError("AssignProcessToJobObject", callErr)
	}
	return nil
}

func terminateJob(job syscall.Handle) error {
	ok, _, err := procTerminateJobObject.Call(uintptr(job), 1)
	if ok == 0 {
		return winCallError("TerminateJobObject", err)
	}
	return nil
}

// An inherited output pipe can keep cmd.Wait blocked after a successful
// exit. Reap residual descendants of this job once the leader exits, before
// waiting for pipe EOF. os/exec's context watcher remains active throughout.
func drainJobOnExit(cmd *exec.Cmd, job syscall.Handle) {
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	if result, e := syscall.WaitForSingleObject(h, syscall.INFINITE); e == nil && result == syscall.WAIT_OBJECT_0 {
		_ = terminateJob(job)
	}
}

// runCodexQueueCommand runs cmd inside a Job Object with kill-on-close so a
// timeout terminates the whole cmd/powershell/codex process tree, not just the
// direct child. Closing the job after Wait also reaps any remaining descendants.
func runCodexQueueCommand(_ context.Context, cmd *exec.Cmd) ([]byte, error) {
	hideBackgroundConsole(cmd)
	job, err := newKillOnCloseJob()
	if err != nil {
		// If the job cannot be created, fall back to the direct process kill
		// configured by exec.CommandContext rather than failing delivery.
		return cmd.CombinedOutput()
	}
	defer func() { _ = syscall.CloseHandle(job) }()

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	ready := make(chan struct{})
	var assigned atomic.Bool
	cmd.Cancel = func() error {
		<-ready
		if assigned.Load() {
			if err := terminateJob(job); err == nil {
				return nil
			}
		}
		if cmd.Process != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	if err := cmd.Start(); err != nil {
		close(ready)
		return nil, err
	}
	if assignErr := assignProcessToJob(job, cmd.Process); assignErr == nil {
		assigned.Store(true)
	}
	close(ready)
	if assigned.Load() {
		drainJobOnExit(cmd, job)
	}
	err = cmd.Wait()
	return out.Bytes(), err
}

// Preserve the custom CmdLine used by batchCommand and any existing flags.
func hideBackgroundConsole(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
