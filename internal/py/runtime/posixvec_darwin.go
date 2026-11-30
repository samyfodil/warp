package runtime

// preadv and pwritev take no flags on macOS, which has no preadv2; vecFlagsCheck refuses them
// first, as argument_unavailable_error does.
func vecFlagsCheck(fn string, flags int) func() error {
	return func() error {
		if flags != 0 {
			return raise("NotImplementedError", "%s: flags unavailable on this platform", fn)
		}
		return nil
	}
}
