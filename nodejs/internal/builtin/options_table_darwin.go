package builtin

import _ "embed"

// nodeoptions_darwin.json is the same table from node's darwin build: the same options and values,
// in the order that build's option map iterates them, which process.allowedNodeEnvironmentFlags shows.
//
//go:embed nodeoptions_darwin.json
var nodeOptionsJSON []byte
