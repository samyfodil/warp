package hostos

import "os"

// DieBySignal ends the process as sig would end it on Windows, which has no terminating signals: a
// console's Ctrl+C (SIGINT) with STATUS_CONTROL_C_EXIT, as the C runtime's default handler ends
// it; any other signal with exit status 128+sig.
func DieBySignal(sig int) {
	if sig == 2 {
		os.Exit(0xC000013A)
	}
	os.Exit(128 + sig)
}
