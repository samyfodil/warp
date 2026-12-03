package builtin

import _ "embed"

// nodeoptions_windows.json is the same table from node's Windows build: the same options and
// values, in the order that build's option map iterates them, which
// process.allowedNodeEnvironmentFlags shows.
//
//go:embed nodeoptions_windows.json
var nodeOptionsJSON []byte
