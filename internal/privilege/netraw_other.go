//go:build !linux

// Package privilege adjusts what the running process is allowed to do.
package privilege

// RaiseNetRaw does nothing here: only Linux has capabilities.
func RaiseNetRaw() {}

// BecomeOwnerOf does nothing here.
func BecomeOwnerOf(string) error { return nil }
