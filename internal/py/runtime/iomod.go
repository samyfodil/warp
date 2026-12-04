package runtime

// printTo writes print's pieces to a file object, one write call each, as CPython's print does.
func (r *Runtime) printTo(f Value, parts []string, sep, end string) error {
	fn, self, err := r.loadMethod(f, "write")
	if err != nil {
		return raise("AttributeError", "'%s' object has no attribute 'write'", r.typeName(f))
	}
	write := func(s string) error {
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
	for i, p := range parts {
		if i > 0 {
			if err := write(sep); err != nil {
				return err
			}
		}
		if err := write(p); err != nil {
			return err
		}
	}
	return write(end)
}
