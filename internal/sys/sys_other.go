//go:build !windows

package sys

import (
	"bufio"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func hiddenOrSystem(fs.FileInfo) bool { return false }
func CloudOnly(fs.FileInfo) bool      { return false }
func OpenFile(p string) error         { return exec.Command("xdg-open", p).Start() }
func Reveal(p string) error           { return exec.Command("xdg-open", filepath.Dir(p)).Start() }
func OpenUI(url string) error         { return exec.Command("xdg-open", url).Start() }
func LowerPriority()                  { _ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10) }
func Quiet(*exec.Cmd)                 {}
func Tie(*exec.Cmd)                   {}
func Recycle(p string) error          { return exec.Command("gio", "trash", p).Run() }
func OnBattery() bool                 { return false }
func Autostart() bool                 { return false }
func SetAutostart(bool) error         { return nil }
func MoveAutostart(string)            {}
func Alert(string, string)            {}
func Menu() bool                      { return false }
func SetMenu(bool, []string) error    { return nil }
func Turn(string) func()              { return func() {} }
func SystemFolder(p string) bool      { return ProtectedFolder(p) == "That is a system folder." }
func Ask(string, string) bool         { return false }
func Others() []Copy                  { return nil }
func Drives() []string                { return []string{"/"} }
func CanAutostart() bool              { return false }

// Copy is a running copy of this app. Only Windows needs it, for updates.
type Copy struct{ Exe string }

func (Copy) Ends(time.Duration) {}

// WatchTree does nothing here. The regular look every half hour still finds new files.
func WatchTree(string, bool, <-chan struct{}, func(string, bool)) error { return nil }

func FreeRAMMB() int {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if v, ok := strings.CutPrefix(s.Text(), "MemAvailable:"); ok {
			n, _ := strconv.Atoi(strings.Fields(v)[0])
			return n / 1024
		}
	}
	return 0
}

func DataDir() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "share", "namakaran")
}

// MoveNoReplace moves a file and fails if the target already exists.
func MoveNoReplace(src, dst string) error {
	return unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
}

func IsOtherDrive(err error) bool { return err == unix.EXDEV }

func ProtectedFolder(p string) string {
	for _, bad := range []string{"/etc", "/usr", "/bin", "/lib", "/proc", "/sys", "/dev", "/boot"} {
		if Inside(p, bad) {
			return "That is a system folder."
		}
	}
	if PathKey(p) == "/" {
		return "Choose a folder, not the whole drive."
	}
	if h, _ := os.UserHomeDir(); PathKey(p) == PathKey(h) {
		return "Choose a folder inside your home folder, such as Downloads."
	}
	return ""
}
