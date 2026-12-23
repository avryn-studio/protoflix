//go:build windows

package mediaexec

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// EndWithServer makes Windows stop what this process starts from now on when
// this process ends, even killed at once: what Pdeathsig does under Linux.
// The process joins a job of its own, which its children enter as they are
// created. The only handle on the job is this process's, never closed nor
// inherited: Windows closes it when the process ends, and with it the job.
//
// Only this process and what it starts are in the job, never what started it.
// A program meant to outlive the server (an installer) could not be started
// from it: no update does so, the server only leaves a request (updates).
func EndWithServer() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create the job: %w", err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("set the job: %w", err)
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("join the job: %w", err)
	}
	return nil
}
