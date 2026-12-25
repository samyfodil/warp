package runtime

// printTo writes print's n pieces, sep between them and end after, to a file object, one write call
// each, as CPython's print does through PyFile_WriteObject: every write looks the file's write up
// again and then makes its text (piece i), so the method is held only for its own call.
func (r *Runtime) printTo(f Value, n int, piece func(i int) (string, error), sep, end string) error {
	write := func(text func() (string, error)) error {
		mark := len(r.roots)
		defer r.dropRoots(mark)
		fn, self, err := r.loadMethod(f, "write")
		if err != nil {
			return raise("AttributeError", "'%s' object has no attribute 'write'", r.typeName(f))
		}
		r.hold(fn) // across the piece's __str__ and the write, which run Python
		s, err := text()
		if err != nil {
			return err
		}
		v, err := r.newStr(s)
		if err != nil {
			return err
		}
		call := []Value{v}
		if self.Kind != 0 {
			call = append([]Value{self}, v)
		}
		_, err = r.call(fn, call)
		return err
	}
	text := func(s string) func() (string, error) { return func() (string, error) { return s, nil } }
	for i := range n {
		if i > 0 {
			if err := write(text(sep)); err != nil {
				return err
			}
		}
		if err := write(func() (string, error) { return piece(i) }); err != nil {
			return err
		}
	}
	return write(text(end))
}
