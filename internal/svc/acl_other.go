//go:build !windows

package svc

// secureFolder has nothing to do here: the mode of a folder says who may read it.
func secureFolder(string, bool) error { return nil }
