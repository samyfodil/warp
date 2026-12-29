package net_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// A read that meets the reset of a connection whose peer closed is ECONNRESET, as libuv's TCP read
// reports Windows' WSAECONNABORTED. Unix reads the peer's end first, so the case is Windows' own.
//
// Ablate: drop readErr in Stream.read (ECONNABORTED).
func TestReadReset(t *testing.T) { nodetest.Check(t, "testdata/read_reset.js", nil) }
