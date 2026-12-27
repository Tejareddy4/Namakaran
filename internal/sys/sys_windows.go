//go:build windows

package sys

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	attrHidden       = 0x2
	attrSystem       = 0x4
	attrOffline      = 0x1000
	attrRecallOpen   = 0x40000
	attrRecallAccess = 0x400000
	createNoWindow   = 0x08000000
	runKey           = `Software\Microsoft\Windows\CurrentVersion\Run`
)

var (
	shell32          = windows.NewLazySystemDLL("shell32.dll")
	fileOperation    = shell32.NewProc("SHFileOperationW")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	getPower         = kernel32.NewProc("GetSystemPowerStatus")
	globalMemory     = kernel32.NewProc("GlobalMemoryStatusEx")
	setPriorityClass = kernel32.NewProc("SetPriorityClass")
)

func attrs(info fs.FileInfo) uint32 {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes
	}
	return 0
}

func hiddenOrSystem(i fs.FileInfo) bool { return attrs(i)&(attrHidden|attrSystem) != 0 }

// CloudOnly is true for OneDrive files that are not on the disk. Reading one would download it.
func CloudOnly(i fs.FileInfo) bool {
	return attrs(i)&(attrOffline|attrRecallOpen|attrRecallAccess) != 0
}

func shellOpen(target string) error {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, verb, t, nil, nil, windows.SW_SHOWNORMAL)
}

func OpenFile(p string) error { return shellOpen(p) }

func Reveal(p string) error {
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + p + `"`}
	return c.Start()
}

// OpenUI opens the screen in a plain Edge window, or in the default browser if Edge is missing.
func OpenUI(url string) error {
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		exe := filepath.Join(os.Getenv(env), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(exe); err == nil {
			if exec.Command(exe, "--app="+url, "--window-size=1220,720").Start() == nil {
				return nil
			}
		}
	}
	return shellOpen(url)
}

func LowerPriority() {
	setPriorityClass.Call(uintptr(windows.CurrentProcess()), windows.BELOW_NORMAL_PRIORITY_CLASS)
}

// Quiet hides the console window of a helper process and lets the person's own programs go first.
// Not IDLE_PRIORITY_CLASS: Windows then starved the AI for over a minute, even with the processor nearly free.
func Quiet(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | windows.BELOW_NORMAL_PRIORITY_CLASS}
}

// job closes its members when this app ends, however it ends.
var job = sync.OnceValue(func() windows.Handle {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	var i windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	i.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&i)), uint32(unsafe.Sizeof(i)))
	return h
})

// Tie makes a started helper close together with this app, even after a crash, so the model never stays in memory alone.
func Tie(c *exec.Cmd) {
	if p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(c.Process.Pid)); err == nil {
		windows.AssignProcessToJobObject(job(), p)
		windows.CloseHandle(p)
	}
}

// Recycle sends a file to the Recycle Bin. Windows asks first if the drive has none.
func Recycle(p string) error {
	from, err := windows.UTF16FromString(p)
	if err != nil {
		return err
	}
	from = append(from, 0) // the list of files ends with an empty name
	op := struct {
		hwnd     uintptr
		what     uint32
		from, to *uint16
		flags    uint16
		aborted  int32
		names    uintptr
		title    *uint16
	}{what: 3 /* delete */, from: &from[0], flags: 0x40 | 0x10 | 0x4 | 0x400 | 0x4000} // allow undo, no questions, silent, no error box, warn before a real delete
	r, _, _ := fileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 || op.aborted != 0 {
		return errors.New("Windows could not move it to the Recycle Bin")
	}
	return nil
}

func OnBattery() bool {
	var s struct {
		AC, Flag, Percent, Sys byte
		Life, Full             uint32
	}
	if r, _, _ := getPower.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return false
	}
	return s.AC == 0
}

func FreeRAMMB() int {
	var m struct {
		Length, Load                                             uint32
		TotalPhys, AvailPhys, TotalPage, AvailPage, TV, AV, AExt uint64
	}
	m.Length = uint32(unsafe.Sizeof(m))
	if r, _, _ := globalMemory.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return 0
	}
	return int(m.AvailPhys >> 20)
}

func CanAutostart() bool { return true }

func Autostart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("Namakaran")
	return err == nil && v != ""
}

func SetAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue("Namakaran"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue("Namakaran", `"`+exe+`" --background`)
}

const menuKey = `Software\Classes\SystemFileAssociations\.%s\shell\Namakaran`
const menuFolderKey = `Software\Classes\Directory\shell\Namakaran`

// Menu reports whether the right-click menu starts this copy of the app.
func Menu() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, menuFolderKey+`\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("")
	exe, _ := os.Executable()
	return strings.HasPrefix(strings.ToLower(v), strings.ToLower(`"`+exe+`"`))
}

// SetMenu adds Namakaran to the right-click menu of folders and of files with these endings, or takes it out.
func SetMenu(on bool, endings []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	keys := map[string][2]string{menuFolderKey: {"Name the files in here with Namakaran", `--folder "%1"`}}
	for _, x := range endings {
		keys[fmt.Sprintf(menuKey, x)] = [2]string{"Rename with Namakaran", `--name "%1"`}
	}
	for path, v := range keys {
		if !on {
			registry.DeleteKey(registry.CURRENT_USER, path+`\command`)
			if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil && !errors.Is(err, registry.ErrNotExist) {
				return err
			}
			continue
		}
		for sub, values := range map[string]map[string]string{
			"":         {"": v[0], "Icon": `"` + exe + `"`, "MultiSelectModel": "Player"}, // Player: also for more than 15 files at once
			`\command`: {"": `"` + exe + `" ` + v[1]},
		} {
			k, _, err := registry.CreateKey(registry.CURRENT_USER, path+sub, registry.SET_VALUE)
			if err != nil {
				return err
			}
			for name, text := range values {
				err = errors.Join(err, k.SetStringValue(name, text))
			}
			k.Close()
			if err != nil {
				return err
			}
		}
	}
	shell32.NewProc("SHChangeNotify").Call(0x08000000, 0, 0, 0) // file associations changed
	return nil
}

// Turn waits until no other start of the app with the same name is under way. Selecting many files and choosing Rename
// starts the app once for each of them. The caller must call done on the same goroutine.
func Turn(name string) (done func()) {
	n, _ := windows.UTF16PtrFromString(`Local\Namakaran-` + fmt.Sprintf("%x", crc32.ChecksumIEEE([]byte(name))))
	runtime.LockOSThread() // a mutex belongs to a thread
	h, err := windows.CreateMutex(nil, false, n)
	if err != nil && h == 0 {
		return runtime.UnlockOSThread
	}
	windows.WaitForSingleObject(h, 30000)
	return func() {
		windows.ReleaseMutex(h)
		windows.CloseHandle(h)
		runtime.UnlockOSThread()
	}
}

// MoveAutostart replaces a "start with Windows" entry left by an older name of the app.
func MoveAutostart(old string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if _, _, err := k.GetStringValue(old); err == nil && k.DeleteValue(old) == nil {
		SetAutostart(true)
	}
}

func Alert(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONINFORMATION)
}

// Ask shows a question with Yes and No.
func Ask(title, text string) bool {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	r, _ := windows.MessageBox(0, m, t, windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_SETFOREGROUND)
	return r == 6 // Yes
}

// Others lists the other running copies of this app, whatever their version, also under its earlier name Beeruva. The caller must Close each one.
func Others() (out []Copy) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
		name := strings.ToLower(windows.UTF16ToString(p.ExeFile[:]))
		if name != "namakaran.exe" && name != "beeruva.exe" || p.ProcessID == windows.GetCurrentProcessId() {
			continue
		}
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.ProcessID)
		if err != nil { // it belongs to someone else on this computer
			continue
		}
		buf := make([]uint16, 4096)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
			windows.CloseHandle(h)
			continue
		}
		out = append(out, Copy{windows.UTF16ToString(buf[:n]), uintptr(h)})
	}
	return out
}

// Copy is a running copy of this app.
type Copy struct {
	Exe    string
	handle uintptr
}

// Ends waits until the copy has closed. After that time it is stopped, because version 1 cannot be asked to close.
func (c Copy) Ends(wait time.Duration) {
	h := windows.Handle(c.handle)
	if r, _ := windows.WaitForSingleObject(h, uint32(wait.Milliseconds())); r != windows.WAIT_OBJECT_0 {
		windows.TerminateProcess(h, 1)
		windows.WaitForSingleObject(h, 5000)
	}
	windows.CloseHandle(h)
}

func Drives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return []string{`C:\`}
	}
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<i) != 0 {
			out = append(out, string(rune('A'+i))+`:\`)
		}
	}
	return out
}

func DataDir() string {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return filepath.Join(d, "Namakaran")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "AppData", "Local", "Namakaran")
}

func long(p string) string {
	if len(p) < 240 || strings.HasPrefix(p, `\\?\`) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}

// WatchTree calls changed with the path inside dir of every file or folder that appears, changes or goes, until stop
// is closed; added is true for one that appears. It calls changed with "" when Windows had too much to report at once. One handle covers all inner folders,
// so people can still rename and delete those.
func WatchTree(dir string, deep bool, stop <-chan struct{}, changed func(name string, added bool)) error {
	p, err := windows.UTF16PtrFromString(long(dir))
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	// Windows writes here while the call is pending. The goroutine below shares it, which keeps it at a fixed place.
	w := &struct {
		buf [16 << 10]uint32 // 64 KB, the most a network drive accepts
		ov  windows.Overlapped
	}{}
	done := make(chan struct{})
	ended := make(chan struct{})
	defer func() { close(done); <-ended }()
	go func() {
		defer close(ended)
		select {
		case <-stop:
			windows.CancelIoEx(h, &w.ov)
		case <-done:
		}
	}()
	for {
		w.ov = windows.Overlapped{HEvent: event}
		if err := windows.ReadDirectoryChanges(h, (*byte)(unsafe.Pointer(&w.buf)), uint32(unsafe.Sizeof(w.buf)), deep,
			windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME|windows.FILE_NOTIFY_CHANGE_SIZE|windows.FILE_NOTIFY_CHANGE_LAST_WRITE, nil, &w.ov, 0); err != nil {
			return err
		}
		select {
		case <-stop: // it closed before there was anything to cancel
			windows.CancelIoEx(h, &w.ov)
		default:
		}
		var n uint32
		if err := windows.GetOverlappedResult(h, &w.ov, &n, true); errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
			return nil
		} else if err != nil {
			return err
		}
		if n == 0 {
			changed("", false)
		}
		for at := uint32(0); n > 0; {
			i := (*windows.FileNotifyInformation)(unsafe.Add(unsafe.Pointer(&w.buf), at))
			changed(windows.UTF16ToString(unsafe.Slice(&i.FileName, i.FileNameLength/2)), i.Action == windows.FILE_ACTION_ADDED || i.Action == windows.FILE_ACTION_RENAMED_NEW_NAME)
			if i.NextEntryOffset == 0 {
				break
			}
			at += i.NextEntryOffset
		}
	}
}

// MoveNoReplace moves a file and fails if the target already exists.
func MoveNoReplace(src, dst string) error {
	s, err := windows.UTF16PtrFromString(long(src))
	if err != nil {
		return err
	}
	d, err := windows.UTF16PtrFromString(long(dst))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(s, d, windows.MOVEFILE_WRITE_THROUGH)
}

func IsOtherDrive(err error) bool { return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) }

// SystemFolder reports whether a path belongs to Windows or to a program.
func SystemFolder(p string) bool {
	for _, env := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramData", "APPDATA", "LOCALAPPDATA"} {
		if d := os.Getenv(env); d != "" && Inside(p, d) {
			return true
		}
	}
	return false
}

func ProtectedFolder(p string) string {
	if v := filepath.VolumeName(p); len(PathKey(p)) <= len(v)+1 {
		return "Choose a folder, not the whole drive."
	}
	if SystemFolder(p) {
		return "That folder belongs to Windows or your programs."
	}
	if h, _ := os.UserHomeDir(); h != "" && Inside(h, p) {
		return "Choose a folder inside your user folder, such as Downloads."
	}
	return ""
}
