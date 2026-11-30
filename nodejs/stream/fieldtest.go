package stream

import "github.com/samyfodil/warp/js"

// fieldTest is a getter's flag test on a state's bits: (bits & m1) == w1 && (bits & m2) != w2.
type fieldTest struct{ m1, w1, m2, w2 int64 }

// bitsSet is the test of the getter that answers whether any of mask's bits is set.
func bitsSet(mask int64) *fieldTest { return &fieldTest{0, 0, mask, 0} }

// bitsAre is the test of the getter that answers whether mask's bits are want.
func bitsAre(mask, want int64) *fieldTest { return &fieldTest{mask, want, 0, 1} }

// stateProp is a receiver's property holding a state of the kind that has fields internal fields.
type stateProp struct {
	name   string
	fields int
}

var (
	readableState = stateProp{"_readableState", rfCount}
	writableState = stateProp{"_writableState", wfCount}
)

// setFieldTest gives getter get the fast path that answers the test t on the bits in the states
// held by the properties states (one or two) of its receiver, which the Go getter answers when it
// cannot.
func setFieldTest(r *js.Runtime, get js.Value, t *fieldTest, states ...stateProp) error {
	n := func(x int64) js.Value { return r.Number(float64(x)) }
	data := js.FastPathData{Values: []js.Value{n(rfBits), n(t.m1), n(t.w1), n(t.m2), n(t.w2)}}
	for _, s := range states {
		data.Keys = append(data.Keys, s.name)
		data.Values = append(data.Values, n(int64(s.fields)))
	}
	return r.SetFastPath(get, js.FastFieldTest, data)
}
