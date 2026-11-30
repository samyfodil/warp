package runtime

import "testing"

// TestRunTryCatch exercises try/catch: explicit and engine throws, nested calls, nested try with
// rethrow, and a return inside a try (the handler is cleaned up).
func TestRunTryCatch(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"catch a thrown value", "var r = 0; try { throw 5; } catch (e) { r = e; } r", 5},
		{"no throw skips catch", "var r = 1; try { r = 2; } catch (e) { r = 9; } r", 2},
		{"try completion value", "var s = 0; try { s = 1 + 2; } catch (e) { s = -1; } s", 3},
		{"catch a TypeError", "var r = 0; var x; try { x.p; } catch (e) { r = 1; } r", 1},
		{"catch a ReferenceError", "var r = 0; try { nope; } catch (e) { r = 1; } r", 1},
		{"catch from a nested call", "function boom() { throw 7; } var r = 0; try { boom(); } catch (e) { r = e; } r", 7},
		{"unwind a deep call chain", "function a() { throw 3; } function b() { a(); } function c() { b(); } var r = 0; try { c(); } catch (e) { r = e; } r", 3},
		{"nested try rethrows", "var r = 0; try { try { throw 1; } catch (a) { throw 2; } } catch (b) { r = b; } r", 2},
		{"rethrow a modified value", "var r = 0; try { try { throw 1; } catch (e) { throw e + 10; } } catch (e2) { r = e2; } r", 11},
		{"catch inside a function", "function safe(x) { try { return x.p; } catch (e) { return -1; } } safe(undefined)", -1},
		{"return inside try", "function f() { try { return 1; } catch (e) { return 2; } } f()", 1},
		{"handler cleaned after return-in-try", "function f() { try { return 1; } catch (e) {} } var r = 0; try { f(); throw 9; } catch (e) { r = e; } r", 9},
	}
	runUserFunctionCases(t, cases)
}
