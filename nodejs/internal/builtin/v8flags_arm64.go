package builtin

import _ "embed"

// v8flags_arm64.json is node 23.11.1's V8 flags on arm64 (v8flags.gen.js).
//
//go:embed v8flags_arm64.json
var v8FlagsJSON []byte

// archEngineFlags are the flags V8 defines for this architecture beyond the table's.
var archEngineFlags map[string]string
