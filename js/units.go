package js

// AppendUnits appends the UTF-16 code units of the string v to dst, decoded where the string lies in
// the arena, with no Go string in between; nothing when v is not a string.
func (v Value) AppendUnits(dst []uint16) ([]uint16, error) {
	if v.r == nil {
		return dst, nil
	}
	if v.r.faultErr != nil {
		return dst, v.r.faultErr
	}
	return v.r.vm.StringUnits(dst, v.val())
}

// StringFromUnits is a string holding the UTF-16 code units, written straight into the arena.
func (r *Runtime) StringFromUnits(units []uint16) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	r.maybeCollect()
	return r.wrapErr(r.vm.StringFromUnits(units))
}
