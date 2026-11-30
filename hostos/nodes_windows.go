package hostos

// Chown and Lchown succeed and change nothing, as libuv's on Windows, which has no POSIX owners.
func (realFs) Chown(string, int, int) error  { return nil }
func (realFs) Lchown(string, int, int) error { return nil }
