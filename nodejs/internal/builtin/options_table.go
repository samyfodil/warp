//go:build !darwin && !windows

package builtin

import _ "embed"

//go:embed nodeoptions.json
var nodeOptionsJSON []byte
