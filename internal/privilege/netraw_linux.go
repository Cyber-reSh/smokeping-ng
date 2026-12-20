//go:build linux

// Package privilege adjusts what the running process is allowed to do.
package privilege

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// RaiseNetRaw switches the capability NET_RAW on when the program is allowed to have it. The container image gives
// the program file the capability as permitted only: an image with the right switched on could not be started at all
// where the container may not have it.
func RaiseNetRaw() {
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	if unix.Capget(&hdr, &data[0]) != nil {
		return
	}
	const bit = 1 << unix.CAP_NET_RAW
	if data[0].Permitted&bit == 0 || data[0].Effective&bit != 0 {
		return
	}
	data[0].Effective |= bit
	// Capabilities belong to a thread, so every thread of the program has to set them.
	_, _, _ = syscall.AllThreadsSyscall(syscall.SYS_CAPSET, uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&data[0])), 0)
	runtime.KeepAlive(&data)
}

// BecomeOwnerOf gives up root and continues as the owner of dir, so that files made there stay writable for the
// service. It changes nothing for other users or when dir belongs to root or does not exist.
func BecomeOwnerOf(dir string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return nil
	}
	if err := syscall.Setgroups([]int{}); err != nil {
		return err
	}
	if err := syscall.Setgid(int(st.Gid)); err != nil {
		return err
	}
	return syscall.Setuid(int(st.Uid))
}
