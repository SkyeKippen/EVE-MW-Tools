package auth

import (
	"os"
	"strconv"
	"strings"
)

// AdminCharactersEnv names the characters whose users may open the Admin
// pages, in config/.env: character names or IDs, separated by commas, e.g.
// ADMIN_CHARACTERS=Skye Meadows. Signing in with any of their alts counts.
// With it unset, nobody is admin.
const AdminCharactersEnv = "ADMIN_CHARACTERS"

// IsAdminCharacter reports whether the character is named in the
// comma-separated list, by ID or by name (any case).
func IsAdminCharacter(list string, characterID int64, characterName string) bool {
	for _, entry := range strings.Split(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if id, err := strconv.ParseInt(entry, 10, 64); err == nil {
			if id == characterID {
				return true
			}
			continue
		}
		if strings.EqualFold(entry, strings.TrimSpace(characterName)) {
			return true
		}
	}
	return false
}

// AdminCharacters is the ADMIN_CHARACTERS list from config/.env.
func AdminCharacters() string {
	return os.Getenv(AdminCharactersEnv)
}
