//go:build !windows

package vision

import "errors"

type runtimeLib struct{}
type model struct{}

var errOnlyWindows = errors.New("photo search needs Windows")

func loadRuntime(string, int) (*runtimeLib, error)                 { return nil, errOnlyWindows }
func (*runtimeLib) load(string, string, ...string) (*model, error) { return nil, errOnlyWindows }

func run[T float32 | int64](*model, []T, []int64, ...int) ([][]float32, error) {
	return nil, errOnlyWindows
}
