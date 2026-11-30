//go:build !darwin

package builtin

import _ "embed"

//go:embed nodeoptions.json
var nodeOptionsJSON []byte
