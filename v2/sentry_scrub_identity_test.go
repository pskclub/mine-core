package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A Thai ID number and the laser code on the back of the card are together what
// an identity check asks for. They are secrets, whatever the field is called.
func TestScrubber_masksIdentityDocuments(t *testing.T) {
	sc := newScrubber(nil, nil)
	for _, key := range []string{
		"id_card", "idCard", "id_card_number", "citizen_id", "citizenId",
		"national_id", "nationalId", "laser_code", "laserId", "passport_no",
	} {
		assert.True(t, sc.sensitive(key), key)
	}
	for _, key := range []string{"id", "user_id", "card_type", "nationality", "status"} {
		assert.False(t, sc.sensitive(key), key)
	}
}
