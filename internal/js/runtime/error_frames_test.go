package runtime

import "testing"

// TestErrorCtorFrames checks the frames, with positions, of errors the Error constructors make and of
// Error.captureStackTrace, and the constructor frames a trace taken inside one shows, against node.
// It runs without Error.prototype.stack, as node 23 does: each error owns its stack accessor, so an
// error whose new.target is a plain function has a stack too.
//
// Ablations (each fails it):
//   - skipThrough always the first frame: subclass shows "at new E", subclassCtor "at new E1".
//   - skipThrough through every function, bound and proxy too: capBound, capProxy, ntBound and
//     ntProxy show nothing.
//   - the Error constructors capture first: limitZeroInToString shows its frame.
//   - TypeError's frame hidden again: typeErrMsg and typeErrCall lack it, and typeErr loses its own
//     frame to the skip of the constructor's.
func TestErrorCtorFrames(t *testing.T) {
	checkNodeFixture(t, "error_frames", WithoutFeatures(FeatureErrorStackAccessor))
}
