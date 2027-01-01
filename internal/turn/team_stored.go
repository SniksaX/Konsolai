package turn

import (
	"encoding/json"
	"fmt"

	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
)

// StoredCard is the card of a team of the database, with its internal names.
func StoredCard(t store.Team) (team.Card, error) {
	var c team.Card
	if err := json.Unmarshal(t.Card, &c); err != nil {
		return c, fmt.Errorf("the card of the team %s cannot be read: %w", t.Name, err)
	}
	c.Title = t.Name
	return c.Named(), nil
}
