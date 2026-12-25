//go:build linux

package mod29

import "syscall"

func Run() int {
	return int(syscall.Getpid())
}
