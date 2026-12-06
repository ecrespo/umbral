//go:build windows

package winjob

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/ecrespo/umbral/internal/sandbox/domain"
)

const jobObjectUILimitAll = 0x000000FF

func probe(helper string) domain.Status {
	if helper == "" {
		return domain.Status{State: domain.StateUnavailable, Reason: domain.ReasonNoHelper}
	}
	job, err := createRestrictedJob(DefaultLimits())
	if err != nil {
		return domain.Status{State: domain.StateUnavailable, Reason: "winjob_unavailable"}
	}
	_ = windows.CloseHandle(job)
	return domain.Status{
		State:     domain.StateEnforcing,
		Mechanism: Mechanism,
		Network:   false,
	}
}

func createRestrictedJob(lim Limits) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = windows.CloseHandle(job)
		}
	}()

	var ext windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	var flags uint32 = windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION
	if lim.KillOnClose {
		flags |= windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	}
	if lim.MaxProcesses > 0 {
		flags |= windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
		ext.BasicLimitInformation.ActiveProcessLimit = lim.MaxProcesses
	}
	if lim.MaxMemoryBytes > 0 {
		flags |= windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		ext.JobMemoryLimit = uintptr(lim.MaxMemoryBytes)
	}
	ext.BasicLimitInformation.LimitFlags = flags
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&ext)), // #nosec G103 -- Windows kernel struct pointer
		uint32(unsafe.Sizeof(ext)),
	); err != nil {
		return 0, fmt.Errorf("set job extended limits: %w", err)
	}

	if lim.RestrictUI {
		var ui uint32 = jobObjectUILimitAll
		if _, err := windows.SetInformationJobObject(
			job,
			windows.JobObjectBasicUIRestrictions,
			uintptr(unsafe.Pointer(&ui)), // #nosec G103 -- Windows kernel struct pointer
			uint32(unsafe.Sizeof(ui)),
		); err != nil {
			return 0, fmt.Errorf("set job UI restrictions: %w", err)
		}
	}

	ok = true
	return job, nil
}

// Exec runs argv inside a freshly created restricted Windows Job Object (process cap, memory
// cap, UI isolation, non-inheritable handles, and KILL_ON_JOB_CLOSE) and exits with the
// child's exit code.
func Exec(profileArg string, argv []string) error {
	if len(argv) == 0 {
		return errors.New("sandbox: winjob: no command given")
	}
	p, err := domain.Decode(profileArg)
	if err != nil {
		return err
	}
	if p.Net != nil {
		return domain.ErrNoNetwork
	}
	job, err := createRestrictedJob(DefaultLimits())
	if err != nil {
		return fmt.Errorf("sandbox: winjob: %w", err)
	}
	defer func() { _ = windows.CloseHandle(job) }()

	cmd := exec.Command(argv[0], argv[1:]...) // #nosec G204 -- sandbox helper launches caller's validated argv
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_BREAKAWAY_FROM_JOB,
	}
	if err := cmd.Start(); err != nil {
		// Retry without CREATE_BREAKAWAY_FROM_JOB when already inside a parent job without breakaway permission.
		cmd.SysProcAttr.CreationFlags = windows.CREATE_SUSPENDED
		if err2 := cmd.Start(); err2 != nil {
			return fmt.Errorf("sandbox: winjob: start %s: %w", argv[0], err2)
		}
	}

	procHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = cmd.Process.Kill()
		return fmt.Errorf("sandbox: winjob: open child process: %w", err)
	}
	assignErr := windows.AssignProcessToJobObject(job, procHandle)
	_ = windows.CloseHandle(procHandle)
	if assignErr != nil {
		_ = cmd.Process.Kill()
		return fmt.Errorf("sandbox: winjob: assign child to job: %w", assignErr)
	}

	// Resume main thread of suspended process.
	if err := resumeProcessThreads(uint32(cmd.Process.Pid)); err != nil {
		_ = cmd.Process.Kill()
		return fmt.Errorf("sandbox: winjob: resume child: %w", err)
	}

	waitErr := cmd.Wait()
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			os.Exit(ee.ExitCode())
		}
		return waitErr
	}
	os.Exit(0)
	return nil
}

func resumeProcessThreads(pid uint32) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	if err := windows.Thread32First(snap, &te); err != nil {
		return err
	}
	resumed := false
	for {
		if te.OwnerProcessID == pid {
			th, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID)
			if err == nil {
				_, _ = windows.ResumeThread(th)
				_ = windows.CloseHandle(th)
				resumed = true
			}
		}
		if err := windows.Thread32Next(snap, &te); err != nil {
			break
		}
	}
	if !resumed {
		return errors.New("no thread found to resume")
	}
	return nil
}
