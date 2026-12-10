//go:build !linux

package main

// hugeTextLater is Linux's: other systems' pages are left as they are.
func hugeTextLater(bool) {}
