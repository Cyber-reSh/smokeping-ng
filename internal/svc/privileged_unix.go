//go:build !windows

package svc

import "os"

// IsPrivileged reports whether the process runs as root.
func (s *OSSystem) IsPrivileged() bool { return os.Geteuid() == 0 }
