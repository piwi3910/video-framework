// Package sets embeds the example set. The set builder shows it to its model.
package sets

import _ "embed"

//go:embed examples/kitchen.json
var Example []byte
