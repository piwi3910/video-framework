// Package fonts embeds the caption font, because a server often has none.
// Noto Sans Bold is under the SIL Open Font License, see OFL.txt.
package fonts

import _ "embed"

// Name is the family that a subtitle file asks for.
const Name = "Noto Sans"

//go:embed NotoSans-Bold.ttf
var NotoSansBold []byte
