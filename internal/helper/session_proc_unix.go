//go:build unix

package helper

import "syscall"

// detachedSysProcAttr starts restored applications in their own session so
// they survive the restore command exiting.
func detachedSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
