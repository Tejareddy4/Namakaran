// Package sys holds everything that differs between Windows and other systems.
package sys

import (
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
)

// PathKey is a comparison key for a path. Windows paths ignore letter case.
func PathKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// Inside reports whether child is the folder parent or somewhere below it.
func Inside(child, parent string) bool {
	c, p := PathKey(child), PathKey(parent)
	if c == p {
		return true
	}
	if !strings.HasSuffix(p, string(filepath.Separator)) {
		p += string(filepath.Separator)
	}
	return strings.HasPrefix(c, p)
}

// Skippable reports files that must never be read or moved.
func Skippable(name string, info fs.FileInfo) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
		return true
	}
	return hiddenOrSystem(info)
}
