package turn

import (
	"fmt"

	"github.com/SniksaX/Konsolai/internal/design"
)

// pickNote tells the router that the message is about an element. It has only
// what Konsolai checked, and no text of the app.
func pickNote(p *design.Picked) string {
	switch {
	case p == nil:
		return ""
	case p.File == "":
		return "\n(The user picked an element of their running app.)"
	default:
		return fmt.Sprintf("\n(The user picked an element of their running app: %s, line %d.)", p.File, p.Line)
	}
}
