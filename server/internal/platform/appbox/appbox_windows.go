//go:build windows

package appbox

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Spec is one program to start in its container.
type Spec struct {
	// Name names the container, known to Windows beforehand (Register).
	Name string
	// Program is the absolute path of the program, Args what follows it.
	Program string
	Args    []string
	Dir     string
	Env     []string
	// Key is a name only this program holds (FolderKey): what is opened to it
	// with GrantKey is closed to the other programs of the same container, and so
	// is its own process.
	Key string
	// Network gives the program the Internet and the local network. Without it
	// Windows refuses every connection, to this machine included.
	Network bool
	// Strict also takes away what Windows leaves to every Store application
	// (a "less privileged" container). It keeps reading the machine's part of the
	// registry: Winsock starts from there, and without Winsock a Go program opens
	// no file at all.
	Strict bool
	// Stdin, Stdout and Stderr, 0 for none.
	Stdin, Stdout, Stderr windows.Handle
	// Files are given as C descriptors 3, 4…: what a program built with
	// Microsoft's runtime reads as "fd 3". Nothing else is inherited.
	Files []windows.Handle
	// Handles are inherited under their own value, for a program that is told it.
	Handles []windows.Handle

	MemoryMiB uint64
	// CPUs caps the processor time, in whole processors; 0 for no cap.
	CPUs float64
}

// Constants of winbase.h and winnt.h missing from x/sys.
const (
	attrSecurityCapabilities = 0x00020009
	attrJobList              = 0x0002000D
	attrChildProcessPolicy   = 0x0002000E
	attrAllPackagesPolicy    = 0x0002000F

	childProcessRestricted = 1
	allPackagesOptOut      = 1

	jobCPURateControl     = 15
	jobCPURateEnable      = 0x1
	jobCPURateHardCap     = 0x4
	jobUIRestrictionsAll  = 0xFF
	crtOpen               = 0x01 // FOPEN of the C runtime
	crtPipe               = 0x08 // FPIPE
	crtDevice             = 0x40 // FDEV
	mitigationNoExtension = 1 << 32
)

type securityCapabilities struct {
	container    *windows.SID
	capabilities *windows.SIDAndAttributes
	count        uint32
	reserved     uint32
}

type cpuRate struct{ flags, rate uint32 }

var (
	userenv              = windows.NewLazySystemDLL("userenv.dll")
	procDerive           = userenv.NewProc("DeriveAppContainerSidFromAppContainerName")
	procCreateProfile    = userenv.NewProc("CreateAppContainerProfile")
	procFolder           = userenv.NewProc("GetAppContainerFolderPath")
	procDeleteProfile    = userenv.NewProc("DeleteAppContainerProfile")
	procDeriveCapability = windows.NewLazySystemDLL("kernelbase.dll").NewProc("DeriveCapabilitySidsFromName")
)

// SID is the identity of the container of this name.
func SID(name string) (*windows.SID, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	var sid *windows.SID
	if hr, _, _ := procDerive.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&sid))); hr != 0 {
		return nil, fmt.Errorf("container identity: 0x%x", uint32(hr))
	}
	defer windows.FreeSid(sid)
	return sid.Copy()
}

// Register makes the container known to Windows for this account, which a
// program needs to start in it: a key of the account's registry and an empty
// folder of its profile. Already there is well. It also lets the container join
// the desktop of this process (openDesktop).
func Register(name string) error {
	if err := register(name); err != nil {
		return err
	}
	sid, err := SID(name)
	if err != nil {
		return err
	}
	return openDesktop(sid)
}

func register(name string) error {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var sid *windows.SID
	hr, _, _ := procCreateProfile.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	if uint32(hr) == hrAlreadyExists {
		return nil
	}
	if hr != 0 {
		return fmt.Errorf("register the container %s: 0x%x", name, uint32(hr))
	}
	_ = windows.FreeSid(sid)
	return nil
}

// Unregister undoes Register.
func Unregister(name string) error {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if hr, _, _ := procDeleteProfile.Call(uintptr(unsafe.Pointer(n))); hr != 0 {
		return fmt.Errorf("remove the container %s: 0x%x", name, uint32(hr))
	}
	return nil
}

// UnregisterAll undoes every Register of this account whose name starts so, for
// an uninstallation.
func UnregisterAll(prefix string) error {
	const list = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppContainer\Mappings`
	k, err := registry.OpenKey(registry.CURRENT_USER, list, registry.READ)
	if err != nil {
		return nil // none at all
	}
	defer k.Close()
	sids, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return err
	}
	var failed error
	for _, sid := range sids {
		one, err := registry.OpenKey(k, sid, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		name, _, err := one.GetStringValue("Moniker")
		one.Close()
		if err != nil || len(name) < len(prefix) || !strings.EqualFold(name[:len(prefix)], prefix) {
			continue
		}
		failed = errors.Join(failed, Unregister(name))
	}
	return failed
}

const hrAlreadyExists = 0x800700B7

// keySID is the identity of a key: a capability of a name of ours, which
// Windows itself gives no meaning to.
func keySID(key string) (*windows.SID, error) { return capabilitySID("protoflix." + key) }

func capabilitySID(name string) (*windows.SID, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	var groups, caps **windows.SID
	var ng, nc uint32
	r, _, err := procDeriveCapability.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&groups)), uintptr(unsafe.Pointer(&ng)),
		uintptr(unsafe.Pointer(&caps)), uintptr(unsafe.Pointer(&nc)))
	if r == 0 || nc == 0 {
		return nil, fmt.Errorf("identity of a capability: %w", err)
	}
	sid, err := (*caps).Copy()
	for _, l := range []struct {
		p **windows.SID
		n uint32
	}{{groups, ng}, {caps, nc}} {
		for _, s := range unsafe.Slice(l.p, l.n) {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(s)))
		}
		_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(l.p)))
	}
	return sid, err
}

// FolderKey is the key of the program that works in this folder. It needs no
// secret: a program gets its keys from the one that starts it, and cannot take
// another. The same folder gives the same key, so its access list never grows.
func FolderKey(dir string) string {
	h := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dir))))
	return "folder." + hex.EncodeToString(h[:16])
}

// Process is a started program.
type Process struct {
	PID    uint32
	handle windows.Handle
	job    windows.Handle
}

// Start starts the program in its container and its job. The job ends it with
// this process: the only handle on it is the one kept here.
func Start(s Spec) (*Process, error) {
	sid, err := SID(s.Name)
	if err != nil {
		return nil, err
	}
	job, err := newJob(s)
	if err != nil {
		return nil, err
	}
	p, err := start(s, sid, job)
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}
	return p, nil
}

func start(s Spec, sid *windows.SID, job windows.Handle) (*Process, error) {
	caps := securityCapabilities{container: sid}
	var list []windows.SIDAndAttributes
	if s.Network {
		for _, t := range []windows.WELL_KNOWN_SID_TYPE{windows.WinCapabilityInternetClientSid,
			windows.WinCapabilityInternetClientServerSid, windows.WinCapabilityPrivateNetworkClientServerSid} {
			c, err := windows.CreateWellKnownSid(t)
			if err != nil {
				return nil, err
			}
			list = append(list, windows.SIDAndAttributes{Sid: c, Attributes: windows.SE_GROUP_ENABLED})
		}
	}
	if s.Strict {
		c, err := capabilitySID("registryRead")
		if err != nil {
			return nil, err
		}
		list = append(list, windows.SIDAndAttributes{Sid: c, Attributes: windows.SE_GROUP_ENABLED})
	}
	if s.Key != "" {
		k, err := keySID(s.Key)
		if err != nil {
			return nil, err
		}
		list = append(list, windows.SIDAndAttributes{Sid: k, Attributes: windows.SE_GROUP_ENABLED})
	}
	if len(list) > 0 {
		caps.capabilities, caps.count = &list[0], uint32(len(list))
	}

	std := [3]windows.Handle{s.Stdin, s.Stdout, s.Stderr}
	var inherit []windows.Handle
	for _, h := range append(append(append([]windows.Handle{}, std[:]...), s.Files...), s.Handles...) {
		if h == 0 || h == windows.InvalidHandle {
			continue
		}
		seen := false
		for _, o := range inherit {
			seen = seen || o == h // the same one twice is refused
		}
		if seen {
			continue
		}
		if err := windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return nil, fmt.Errorf("inherit a handle: %w", err)
		}
		inherit = append(inherit, h)
	}

	attrs, err := windows.NewProcThreadAttributeList(8)
	if err != nil {
		return nil, err
	}
	defer attrs.Delete()
	child, packages := uint32(childProcessRestricted), uint32(allPackagesOptOut)
	mitigation := uint64(mitigationNoExtension)
	type attr struct {
		id   uintptr
		p    unsafe.Pointer
		size uintptr
	}
	set := []attr{
		{attrSecurityCapabilities, unsafe.Pointer(&caps), unsafe.Sizeof(caps)},
		{attrJobList, unsafe.Pointer(&job), unsafe.Sizeof(job)},
		{attrChildProcessPolicy, unsafe.Pointer(&child), unsafe.Sizeof(child)},
		{windows.PROC_THREAD_ATTRIBUTE_MITIGATION_POLICY, unsafe.Pointer(&mitigation), unsafe.Sizeof(mitigation)},
	}
	if s.Strict {
		set = append(set, attr{attrAllPackagesPolicy, unsafe.Pointer(&packages), unsafe.Sizeof(packages)})
	}
	if len(inherit) > 0 {
		set = append(set, attr{windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&inherit[0]), uintptr(len(inherit)) * unsafe.Sizeof(inherit[0])})
	}
	for _, a := range set {
		if err := attrs.Update(a.id, a.p, a.size); err != nil {
			return nil, fmt.Errorf("process attribute 0x%x: %w", a.id, err)
		}
	}

	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = s.Stdin, s.Stdout, s.Stderr
	table := descriptorTable(append(std[:], s.Files...))
	if len(s.Files) > 0 {
		setReserved2(&si.StartupInfo, table)
	}

	app, err := windows.UTF16PtrFromString(s.Program)
	if err != nil {
		return nil, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{s.Program}, s.Args...)))
	if err != nil {
		return nil, err
	}
	var dir *uint16
	if s.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(s.Dir); err != nil {
			return nil, err
		}
	}
	env, err := envBlock(withLocalAppData(s.Env))
	if err != nil {
		return nil, err
	}
	sec, err := processSecurity(s.Key)
	if err != nil {
		return nil, err
	}
	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.DETACHED_PROCESS)
	err = windows.CreateProcess(app, line, sec, sec, len(inherit) > 0, flags, &env[0], dir, &si.StartupInfo, &pi)
	runtime.KeepAlive(list)
	runtime.KeepAlive(table)
	runtime.KeepAlive(sid)
	runtime.KeepAlive(inherit)
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", s.Program, err)
	}
	_ = windows.CloseHandle(pi.Thread)
	return &Process{PID: pi.ProcessId, handle: pi.Process, job: job}, nil
}

// processSecurity keeps a program with a key out of reach of the others of its
// container, which Windows lets open one another. nil without a key.
func processSecurity(key string) (*windows.SecurityAttributes, error) {
	if key == "" {
		return nil, nil
	}
	k, err := keySID(key)
	if err != nil {
		return nil, err
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;" + me.User.Sid.String() + ")(A;;GA;;;" + k.String() + ")")
	if err != nil {
		return nil, fmt.Errorf("rights of the process: %w", err)
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

// Wait returns the exit code, once the program has ended. stop, when not 0, is
// an event that ends the program at once.
//
// For its first seconds the program follows the priority of this process: the
// server sets the launcher's just after it has started it, and Windows does not
// pass a later change on.
func (p *Process) Wait(stop windows.Handle) (int, error) {
	defer windows.CloseHandle(p.job)
	defer windows.CloseHandle(p.handle)
	on := []windows.Handle{p.handle}
	if stop != 0 {
		on = append(on, stop)
	}
	class, _ := windows.GetPriorityClass(windows.CurrentProcess())
	for polls := 0; ; polls++ {
		timeout := uint32(windows.INFINITE)
		if polls < priorityPolls {
			timeout = 50
		}
		ev, err := windows.WaitForMultipleObjects(on, false, timeout)
		if err != nil && ev != uint32(windows.WAIT_TIMEOUT) {
			return -1, err
		}
		if ev == windows.WAIT_OBJECT_0 {
			break
		}
		if ev == windows.WAIT_OBJECT_0+1 {
			_ = p.Kill()
			on, polls = on[:1], priorityPolls // it ends, and its files are closed, before this returns
			continue
		}
		if c, err := windows.GetPriorityClass(windows.CurrentProcess()); err == nil && c != class {
			class = c
			_ = windows.SetPriorityClass(p.handle, c)
		}
	}
	var code uint32
	if err := windows.GetExitCodeProcess(p.handle, &code); err != nil {
		return -1, err
	}
	return int(int32(code)), nil
}

const priorityPolls = 60 // 3 s

// Kill ends the program.
func (p *Process) Kill() error { return windows.TerminateJobObject(p.job, 1) }

// newJob holds the program: it ends with the job, starts nothing, and keeps to
// its memory and its processors.
func newJob(s Spec) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create the job: %w", err)
	}
	fail := func(what string, err error) (windows.Handle, error) {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("%s: %w", what, err)
	}
	var l windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	l.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS |
		windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION
	l.BasicLimitInformation.ActiveProcessLimit = 1
	if s.MemoryMiB > 0 {
		l.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		l.JobMemoryLimit = uintptr(s.MemoryMiB << 20)
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&l)), uint32(unsafe.Sizeof(l))); err != nil {
		return fail("job limits", err)
	}
	ui := windows.JOBOBJECT_BASIC_UI_RESTRICTIONS{UIRestrictionsClass: jobUIRestrictionsAll}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectBasicUIRestrictions,
		uintptr(unsafe.Pointer(&ui)), uint32(unsafe.Sizeof(ui))); err != nil {
		return fail("job window restrictions", err)
	}
	if n := float64(runtime.NumCPU()); s.CPUs > 0 && s.CPUs < n {
		r := cpuRate{flags: jobCPURateEnable | jobCPURateHardCap, rate: uint32(max(s.CPUs/n*10000, 1))}
		if _, err := windows.SetInformationJobObject(job, jobCPURateControl,
			uintptr(unsafe.Pointer(&r)), uint32(unsafe.Sizeof(r))); err != nil {
			return fail("job processor limit", err)
		}
	}
	return job, nil
}

// descriptorTable is how Microsoft's C runtime takes the descriptors of a new
// process (lpReserved2): how many, a byte of flags each, then the handles.
func descriptorTable(hs []windows.Handle) []byte {
	b := make([]byte, 0, 4+9*len(hs))
	b = append(b, byte(len(hs)), byte(len(hs)>>8), 0, 0)
	for _, h := range hs {
		f := byte(0)
		if h != 0 {
			f = crtOpen
			switch t, _ := windows.GetFileType(h); t {
			case windows.FILE_TYPE_PIPE:
				f |= crtPipe
			case windows.FILE_TYPE_CHAR:
				f |= crtDevice
			}
		}
		b = append(b, f)
	}
	for _, h := range hs {
		if h == 0 {
			h = windows.InvalidHandle
		}
		for i := range 8 {
			b = append(b, byte(uint64(h)>>(8*i)))
		}
	}
	return b
}

// setReserved2 fills the two fields x/sys keeps unexported, at the place the
// documented structure gives them.
func setReserved2(si *windows.StartupInfo, table []byte) {
	// STARTUPINFOW: …, WORD wShowWindow, WORD cbReserved2, LPBYTE lpReserved2, HANDLE hStdInput…
	base := unsafe.Pointer(si)
	in := unsafe.Offsetof(si.StdInput)
	*(*uint16)(unsafe.Add(base, unsafe.Offsetof(si.ShowWindow)+2)) = uint16(len(table))
	*(**byte)(unsafe.Add(base, in-unsafe.Sizeof(uintptr(0)))) = &table[0]
}

// withLocalAppData adds the one variable Windows wants to find when it starts a
// program in a container ("the option was not found" otherwise).
func withLocalAppData(env []string) []string {
	for _, kv := range env {
		if len(kv) > 13 && strings.EqualFold(kv[:13], "LOCALAPPDATA=") {
			return env
		}
	}
	return append(env[:len(env):len(env)], "LOCALAPPDATA="+os.Getenv("SystemRoot"))
}

func envBlock(env []string) ([]uint16, error) {
	var out []uint16
	for _, kv := range env {
		u, err := windows.UTF16FromString(kv)
		if err != nil {
			return nil, err
		}
		out = append(out, u...)
	}
	return append(out, 0, 0), nil
}

// Grant lets the container of this name into a folder or a file: read only, or
// all but changing its rights. What the folder already allows stays, and what
// is made in it later follows.
func Grant(path, name string, write bool) error {
	sid, err := SID(name)
	if err != nil {
		return err
	}
	return grant(path, sid, write)
}

// GrantKey is Grant for the one program that holds this key.
func GrantKey(path, key string, write bool) error {
	sid, err := keySID(key)
	if err != nil {
		return err
	}
	return grant(path, sid, write)
}

func grant(path string, sid *windows.SID, write bool) error {
	name := longPath(path)
	sd, err := windows.GetNamedSecurityInfo(name, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read the rights of %s: %w", path, err)
	}
	old, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read the rights of %s: %w", path, err)
	}
	mask := windows.ACCESS_MASK(windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE)
	if write {
		mask = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE | windows.DELETE | fileDeleteChild
	}
	if allows(old, sid, mask) {
		return nil
	}
	who := windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeValue: windows.TrusteeValueFromSID(sid)}
	entries := []windows.EXPLICIT_ACCESS{{AccessPermissions: mask, AccessMode: windows.GRANT_ACCESS,
		Inheritance: windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT, Trustee: who}}
	if write {
		// To work in the folders. For a file the same right would be to run it.
		entries = append(entries, windows.EXPLICIT_ACCESS{AccessPermissions: windows.FILE_TRAVERSE, AccessMode: windows.GRANT_ACCESS,
			Inheritance: windows.SUB_CONTAINERS_ONLY_INHERIT, Trustee: who})
	}
	acl, err := windows.ACLFromEntries(entries, old)
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(name, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("open %s to the container: %w", path, err)
	}
	runtime.KeepAlive(sd)
	runtime.KeepAlive(sid)
	return nil
}

// allows says whether an entry of this list already gives sid these rights.
func allows(acl *windows.ACL, sid *windows.SID, mask windows.ACCESS_MASK) bool {
	if acl == nil {
		return false
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, i, &ace) != nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			continue
		}
		if ace.Mask&mask == mask && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE == 0 &&
			(*windows.SID)(unsafe.Pointer(&ace.SidStart)).Equals(sid) {
			return true
		}
	}
	return false
}

// GrantProgram lets the container read a folder of programs, unless every
// container already may, as in Program Files.
//
// A strict container is not one of "every container": it needs its own entry,
// or the one Program Files has for strict ones.
func GrantProgram(dir, name string, strict bool) error {
	sd, err := windows.GetNamedSecurityInfo(longPath(dir), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read the rights of %s: %w", dir, err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read the rights of %s: %w", dir, err)
	}
	every := "S-1-15-2-1" // ALL APPLICATION PACKAGES
	if strict {
		every = "S-1-15-2-2" // ALL RESTRICTED APPLICATION PACKAGES
	}
	all, err := windows.StringToSid(every)
	if err == nil && allows(acl, all, windows.FILE_GENERIC_READ|windows.FILE_GENERIC_EXECUTE) {
		return nil
	}
	return Grant(dir, name, false)
}

// longPath names an absolute path past the old limit of 260 characters.
func longPath(p string) string {
	if len(p) < 240 || !filepath.IsAbs(p) || strings.HasPrefix(p, `\\?\`) {
		return p
	}
	p = filepath.Clean(p)
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}

// CloseProfile takes from the container the folder Register gave it: what a
// module writes there would escape its disk quota.
func CloseProfile(name string) error {
	sid, err := SID(name)
	if err != nil {
		return err
	}
	str, err := windows.UTF16PtrFromString(sid.String())
	if err != nil {
		return err
	}
	var p *uint16
	if hr, _, _ := procFolder.Call(uintptr(unsafe.Pointer(str)), uintptr(unsafe.Pointer(&p))); hr != 0 {
		return fmt.Errorf("folder of the container: 0x%x", uint32(hr))
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	dir := windows.UTF16PtrToString(p)
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	old, _, err := sd.DACL()
	if err != nil {
		return err
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{AccessMode: windows.REVOKE_ACCESS,
		Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeValue: windows.TrusteeValueFromSID(sid)}}}, old)
	if err != nil {
		return err
	}
	err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
	runtime.KeepAlive(sd)
	runtime.KeepAlive(sid)
	return err
}

const fileDeleteChild = 0x40
