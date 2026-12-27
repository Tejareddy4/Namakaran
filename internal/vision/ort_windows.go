package vision

import (
	"errors"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ONNX Runtime has a C interface: one table of functions. These are places in that table, which only ever grows,
// so they stay right for every later version (onnxruntime_c_api.h, struct OrtApi).
const (
	apiVersion         = 20
	fnErrorMessage     = 2
	fnCreateEnv        = 3
	fnCreateSession    = 7
	fnRun              = 9
	fnCreateOptions    = 10
	fnThreads          = 24
	fnTensor           = 49
	fnTensorData       = 51
	fnCPUMemory        = 69
	fnReleaseStatus    = 93
	fnReleaseValue     = 96
	typeFloat, typeI64 = 1, 7
)

type runtimeLib struct {
	api      *[200]uintptr
	env, mem uintptr
	options  uintptr
}

// at turns an address from the library into a pointer. That memory is not Go's, so it never moves.
func at(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func text(p uintptr) string { return windows.BytePtrToString((*byte)(at(p))) }

// pins keeps Go's memory in its place while the library uses it. Every address below must go through it: a variable on
// the stack would move when the stack grows, and the library would then write to the old place.
type pins struct{ runtime.Pinner }

func addr[T any](p *pins, x *T) uintptr {
	p.Pin(x)
	return uintptr(unsafe.Pointer(x))
}

func (l *runtimeLib) call(fn int, a ...uintptr) error {
	st, _, _ := syscall.SyscallN(l.api[fn], a...)
	if st == 0 {
		return nil
	}
	msg, _, _ := syscall.SyscallN(l.api[fnErrorMessage], st)
	err := errors.New(text(msg))
	syscall.SyscallN(l.api[fnReleaseStatus], st)
	return err
}

func loadRuntime(dir string, threads int) (*runtimeLib, error) {
	// With the full path, Windows also looks in that folder for the libraries this one needs.
	h, err := windows.LoadLibraryEx(filepath.Join(dir, "onnxruntime.dll"), 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	if err != nil {
		return nil, err
	}
	base, err := windows.GetProcAddress(h, "OrtGetApiBase")
	if err != nil {
		return nil, err
	}
	b, _, _ := syscall.SyscallN(base)
	api, _, _ := syscall.SyscallN((*[2]uintptr)(at(b))[0], apiVersion)
	if api == 0 {
		return nil, errors.New("this version of ONNX Runtime is too old")
	}
	l := &runtimeLib{api: (*[200]uintptr)(at(api))}
	var pin pins
	defer pin.Unpin()
	name := []byte("namakaran\x00")
	if err := l.call(fnCreateEnv, 3, addr(&pin, &name[0]), addr(&pin, &l.env)); err != nil {
		return nil, err
	}
	if err := l.call(fnCPUMemory, 1, 0, addr(&pin, &l.mem)); err != nil {
		return nil, err
	}
	if err := l.call(fnCreateOptions, addr(&pin, &l.options)); err != nil {
		return nil, err
	}
	return l, l.call(fnThreads, l.options, uintptr(threads))
}

// model is one loaded network with one input.
type model struct {
	lib *runtimeLib
	h   uintptr
	in  []byte
	out [][]byte
}

func (l *runtimeLib) load(file, in string, out ...string) (*model, error) {
	p, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return nil, err
	}
	m := &model{lib: l, in: append([]byte(in), 0)}
	for _, o := range out {
		m.out = append(m.out, append([]byte(o), 0))
	}
	var pin pins
	defer pin.Unpin()
	return m, l.call(fnCreateSession, l.env, addr(&pin, p), l.options, addr(&pin, &m.h))
}

// run feeds one block of numbers and returns the first sizes[i] numbers of each output.
func run[T float32 | int64](m *model, data []T, shape []int64, sizes ...int) ([][]float32, error) {
	kind := uintptr(typeFloat)
	if unsafe.Sizeof(data[0]) == 8 {
		kind = typeI64
	}
	var pin pins
	defer pin.Unpin()
	var value uintptr
	if err := m.lib.call(fnTensor, m.lib.mem, addr(&pin, &data[0]), uintptr(len(data))*unsafe.Sizeof(data[0]),
		addr(&pin, &shape[0]), uintptr(len(shape)), kind, addr(&pin, &value)); err != nil {
		return nil, err
	}
	defer func() { syscall.SyscallN(m.lib.api[fnReleaseValue], value) }()
	in := addr(&pin, &m.in[0])
	names := make([]uintptr, len(m.out))
	for i, o := range m.out {
		names[i] = addr(&pin, &o[0])
	}
	values := make([]uintptr, len(m.out))
	if err := m.lib.call(fnRun, m.h, 0, addr(&pin, &in), addr(&pin, &value), 1, addr(&pin, &names[0]), uintptr(len(names)), addr(&pin, &values[0])); err != nil {
		return nil, err
	}
	out := make([][]float32, len(values))
	var bad error
	for i, v := range values {
		var p uintptr
		if err := m.lib.call(fnTensorData, v, addr(&pin, &p)); err != nil {
			bad = err
		} else {
			out[i] = append(out[i], unsafe.Slice((*float32)(at(p)), sizes[i])...)
		}
		syscall.SyscallN(m.lib.api[fnReleaseValue], v)
	}
	return out, bad
}
