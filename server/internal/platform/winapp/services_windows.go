//go:build windows

package winapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

// stopWait: the server has 15 s to end what it does (PROTOFLIX_SHUTDOWN_TIMEOUT)
// and may be told more.
const stopWait = 90 * time.Second

func withService(name string, access uint32, f func(s *mgr.Service) error) error {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return fmt.Errorf("reach the service manager: %w", err)
	}
	defer windows.CloseServiceHandle(m)
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	h, err := windows.OpenService(m, n, access)
	if err != nil {
		return fmt.Errorf("service %s: %w", name, err)
	}
	defer windows.CloseServiceHandle(h)
	return f(&mgr.Service{Name: name, Handle: h})
}

// AskUpdater starts the updater: the server's account may do so, and nothing
// else. The service manager starts it, so it is not in the server's job and
// outlives it. Already at work is well: it looks for a request before it ends.
func AskUpdater() error {
	return withService(ServiceUpdate, windows.SERVICE_START, func(s *mgr.Service) error {
		if err := windows.StartService(s.Handle, 0, nil); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return fmt.Errorf("start %s: %w", ServiceUpdate, err)
		}
		return nil
	})
}

// Exists says whether a service is installed.
func Exists(name string) (bool, error) {
	err := withService(name, windows.SERVICE_QUERY_STATUS, func(*mgr.Service) error { return nil })
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, nil
	}
	return err == nil, err
}

// Start starts a service; running already is well.
func Start(name string) error {
	return withService(name, windows.SERVICE_START, func(s *mgr.Service) error {
		if err := windows.StartService(s.Handle, 0, nil); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return fmt.Errorf("start %s: %w", name, err)
		}
		return nil
	})
}

// Stop stops a service and waits for its process to be gone; stopped already is
// well.
func Stop(ctx context.Context, name string) error {
	return withService(name, windows.SERVICE_STOP|windows.SERVICE_QUERY_STATUS, func(s *mgr.Service) error {
		ctx, cancel := context.WithTimeout(ctx, stopWait)
		defer cancel()
		pid := uint32(0)
		for {
			st, err := s.Query()
			if err != nil {
				return err
			}
			if st.ProcessId != 0 {
				pid = st.ProcessId
			}
			if st.State == svc.Stopped {
				return waitGone(ctx, pid)
			}
			if st.State == svc.Running {
				// Refused while it starts or already stops: asked again then.
				if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) &&
					!errors.Is(err, windows.ERROR_SERVICE_CANNOT_ACCEPT_CTRL) {
					return fmt.Errorf("stop %s: %w", name, err)
				}
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("%s does not stop: %w", name, ctx.Err())
			case <-time.After(200 * time.Millisecond):
			}
		}
	})
}

// waitGone waits for a process that said it stopped: until it has ended, the
// database may still be open.
func waitGone(ctx context.Context, pid uint32) error {
	if pid == 0 {
		return nil
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return nil // gone
	}
	defer windows.CloseHandle(h)
	for ctx.Err() == nil {
		if r, err := windows.WaitForSingleObject(h, 200); err != nil || r == windows.WAIT_OBJECT_0 {
			return nil
		}
	}
	return fmt.Errorf("process %d of the service does not end: %w", pid, ctx.Err())
}

// ServiceExe is the program a service runs.
func ServiceExe(name string) (string, error) {
	var exe string
	err := withService(name, windows.SERVICE_QUERY_CONFIG, func(s *mgr.Service) error {
		n := uint32(1024)
		for {
			b := make([]byte, n)
			p := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&b[0]))
			err := windows.QueryServiceConfig(s.Handle, p, n, &n)
			if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) && int(n) > len(b) {
				continue
			}
			if err != nil {
				return err
			}
			args, err := windows.DecomposeCommandLine(windows.UTF16PtrToString(p.BinaryPathName))
			if err != nil || len(args) == 0 {
				return fmt.Errorf("the command of %s cannot be read", name)
			}
			exe = args[0]
			return nil
		}
	})
	return exe, err
}

// Point has both services run the version of this folder, from their next
// start: the one write that changes version. The updater goes last: cut between
// the two, it is still the old one that settles the matter at the next start.
func Point(dir string) error {
	for _, s := range []struct{ name, command string }{{Service, "serve"}, {ServiceUpdate, updateCommand}} {
		line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{filepath.Join(dir, Binary), s.command}))
		if err != nil {
			return err
		}
		err = withService(s.name, windows.SERVICE_CHANGE_CONFIG, func(s *mgr.Service) error {
			return windows.ChangeServiceConfig(s.Handle, windows.SERVICE_NO_CHANGE, windows.SERVICE_NO_CHANGE, windows.SERVICE_NO_CHANGE,
				line, nil, nil, nil, nil, nil, nil)
		})
		if err != nil {
			return fmt.Errorf("point %s at %s: %w", s.name, dir, err)
		}
	}
	return nil
}

// updateCommand is what the updater's service runs.
const updateCommand = "update-service"

type requiredPrivileges struct{ list *uint16 }
type preshutdownInfo struct{ timeout uint32 }

// MakeServices makes both services, or sets those there as they should be.
func MakeServices(dir string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("reach the service manager: %w", err)
	}
	defer m.Disconnect()
	exe := filepath.Join(dir, Binary)
	server := mgr.Config{ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal,
		ServiceStartName: Account, DisplayName: "ProtoFlix", SidType: windows.SERVICE_SID_TYPE_UNRESTRICTED,
		Description: "Serveur multimédia ProtoFlix. Page web : http://localhost:" + DefaultPort + "/"}
	// Nothing but passing through folders: not SeImpersonatePrivilege, which
	// Windows gives to services and by which they are raised to SYSTEM.
	if err := makeService(m, Service, exe, "serve", server, []string{"SeChangeNotifyPrivilege"}); err != nil {
		return err
	}
	updater := mgr.Config{ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal,
		ServiceStartName: "LocalSystem", DisplayName: "ProtoFlix (mises à jour)", SidType: windows.SERVICE_SID_TYPE_UNRESTRICTED,
		Description: "Installe les versions de ProtoFlix signées par le projet, à la demande du serveur, puis s'arrête."}
	if err := makeService(m, ServiceUpdate, exe, updateCommand, updater, nil); err != nil {
		return err
	}
	return serviceRights(ServiceUpdate, UpdaterServiceRights(ServiceSID(Service)))
}

func serviceRights(name, rights string) error {
	sd, err := windows.SecurityDescriptorFromString(rights)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(name, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("rights of %s: %w", name, err)
	}
	return nil
}

// LetPersonControl lets whoever installs start and stop the server from the icon
// beside the clock, without Windows asking each time (ServerServiceRights).
func LetPersonControl() error {
	sid, err := person()
	if err != nil || sid.IsWellKnown(windows.WinLocalSystemSid) { // installed by a script: administrators only, as usual
		return nil
	}
	return serviceRights(Service, ServerServiceRights(sid.String()))
}

// person is the account of this desktop. Not always the one this program runs
// under: Windows may have asked for the password of an administrator.
func person() (*windows.SID, error) {
	token := windows.GetCurrentProcessToken()
	if h, _, _ := shellWindow.Call(); h != 0 {
		var pid uint32
		_, _ = windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		if p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
			defer windows.CloseHandle(p)
			var t windows.Token
			if windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t) == nil {
				defer t.Close()
				token = t
			}
		}
	}
	u, err := token.GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid.Copy()
}

func makeService(m *mgr.Mgr, name, exe, command string, c mgr.Config, privileges []string) error {
	s, err := m.OpenService(name)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		s, err = m.CreateService(name, exe, c, command)
	} else if err == nil {
		c.BinaryPathName = windows.ComposeCommandLine([]string{exe, command})
		err = s.UpdateConfig(c)
	}
	if err != nil {
		return fmt.Errorf("make the service %s: %w", name, err)
	}
	defer s.Close()
	if privileges != nil {
		var list []uint16
		for _, p := range privileges {
			u, err := windows.UTF16FromString(p)
			if err != nil {
				return err
			}
			list = append(list, u...)
		}
		list = append(list, 0)
		if err := windows.ChangeServiceConfig2(s.Handle, windows.SERVICE_CONFIG_REQUIRED_PRIVILEGES_INFO,
			(*byte)(unsafe.Pointer(&requiredPrivileges{&list[0]}))); err != nil {
			return fmt.Errorf("privileges of %s: %w", name, err)
		}
	}
	if name != Service {
		return nil
	}
	if err := windows.ChangeServiceConfig2(s.Handle, windows.SERVICE_CONFIG_PRESHUTDOWN_INFO,
		(*byte)(unsafe.Pointer(&preshutdownInfo{30000}))); err != nil {
		return fmt.Errorf("shutdown of %s: %w", name, err)
	}
	return restarts(s, true)
}

func restarts(s *mgr.Service, on bool) error {
	if !on {
		return s.ResetRecoveryActions()
	}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second}, {Type: mgr.ServiceRestart, Delay: time.Minute}}, 24*3600); err != nil {
		return fmt.Errorf("restarts of %s: %w", s.Name, err)
	}
	return s.SetRecoveryActionsOnNonCrashFailures(true)
}

// Restarts says whether Windows starts the server again when it fails. Not
// during an update: it would come back in the middle of a return to the former
// version, on a database half copied.
func Restarts(on bool) error {
	return withService(Service, windows.SERVICE_CHANGE_CONFIG|windows.SERVICE_START, func(s *mgr.Service) error { return restarts(s, on) })
}

// Stopped says whether a service is stopped.
func Stopped(name string) bool {
	stopped := false
	_ = withService(name, windows.SERVICE_QUERY_STATUS, func(s *mgr.Service) error {
		st, err := s.Query()
		stopped = err == nil && st.State == svc.Stopped
		return err
	})
	return stopped
}

// RemoveServices stops and removes both services; absent ones are passed over.
func RemoveServices(ctx context.Context) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("reach the service manager: %w", err)
	}
	defer m.Disconnect()
	for _, name := range []string{ServiceUpdate, Service} {
		if ok, err := Exists(name); err != nil {
			return err
		} else if !ok {
			continue
		}
		if err := Stop(ctx, name); err != nil {
			return err
		}
		s, err := m.OpenService(name)
		if err != nil {
			return err
		}
		err = s.Delete()
		s.Close()
		if err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			return fmt.Errorf("remove the service %s: %w", name, err)
		}
	}
	return nil
}

// MakeEventSource lets the services write in Windows' event log.
func MakeEventSource() error {
	_ = eventlog.Remove(Service)
	return eventlog.InstallAsEventCreate(Service, eventlog.Error|eventlog.Warning|eventlog.Info)
}

// RemoveEventSource undoes MakeEventSource.
func RemoveEventSource() { _ = eventlog.Remove(Service) }
