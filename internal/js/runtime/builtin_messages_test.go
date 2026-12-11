package runtime

import "testing"

// TestBuiltinMessages checks what builtins throw for a receiver or an argument they refuse, against
// node 26.
func TestBuiltinMessages(t *testing.T) {
	checkNodeFixture(t, "builtin_messages")
}
