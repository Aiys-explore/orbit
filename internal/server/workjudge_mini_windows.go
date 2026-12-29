package server

import (
	"os"
	"syscall"
)

func isolateMiniJudge(p *os.Process) (func(), error) {
	job, err := newKillOnCloseJob()
	if err != nil {
		return nil, err
	}
	closeJob := func() { _ = syscall.CloseHandle(job) }
	if err := assignProcessToJob(job, p); err != nil {
		closeJob()
		return nil, err
	}
	return closeJob, nil
}
