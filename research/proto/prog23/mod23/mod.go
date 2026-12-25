//go:build windows

package mod23

import "syscall"

func Run() int {
	return int(syscall.Getpid())
}
