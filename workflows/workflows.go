// Package workflows embeds the ComfyUI workflow files.
package workflows

import "embed"

//go:embed *.json
var FS embed.FS
