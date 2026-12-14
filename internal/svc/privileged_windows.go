//go:build windows

package svc

import "golang.org/x/sys/windows"

// IsPrivileged reports whether the process runs with administrator rights.
func (s *OSSystem) IsPrivileged() bool { return windows.GetCurrentProcessToken().IsElevated() }
