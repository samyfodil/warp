package domain_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// Entering and leaving domains, the errors of timers, emitters, intercept, bind, ticks and promises
// reaching a domain's 'error' listeners, and what loading domain changes in process and events.
func TestDomain(t *testing.T) { nodetest.CheckProcess(t, "testdata/domain.js", false) }
