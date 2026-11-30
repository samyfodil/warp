//go:build !linux && !darwin

package hostos

// caBundleFiles: these systems keep no CA bundle file the host reads.
var caBundleFiles []string
