package jitcore

// GetterLanding is where a property read's landing starts relative to the address its kernel returns
// to: past the B there and the 20-byte handoff after it.
const GetterLanding = 24

// ConstructLanding is where a construct's landing starts relative to the address its kernel returns
// to, as a property read's does: a promise executor returns there (ExecutorReturnBit).
const ConstructLanding = GetterLanding

const (
	hkGetterLanding    = GetterLanding
	hkConstructLanding = ConstructLanding
)
