package store

import (
	"encoding/json"

	"github.com/piwi3910/video-framework/internal/domain"
)

// SaveSet stores a checked set, or removes it when set is nil. An approved item gets a new draft.
func (t *T) SaveSet(itemID string, set json.RawMessage) (domain.LibraryItem, error) {
	i, err := t.Item(itemID)
	if err != nil {
		return i, err
	}
	if i.Kind != domain.KindPlace {
		return i, domain.Bad("Only places have a set.")
	}
	v, err := t.draft(i)
	if err != nil {
		return i, err
	}
	var code any
	if (domain.ItemVersion{Set: set}).HasSet() {
		code = string(set)
	}
	if err := t.exec(`UPDATE versions SET set_code=? WHERE id=?`, code, v.ID); err != nil {
		return i, err
	}
	t.Emit("item", itemID, i.ProjectID)
	return t.Item(itemID)
}
