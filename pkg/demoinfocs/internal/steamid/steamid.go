// Package steamid converts between the Steam-ID formats found in demos.
// See https://developer.valvesoftware.com/wiki/SteamID
package steamid

import (
	"fmt"
	"strconv"
	"strings"
)

// Parse32 returns the 32-bit account ID of a Steam-ID in text format:
// STEAM_X:Y:Z (universe X 0-5, account ID Z*2+Y) or Steam3's [U:1:N] (account ID N),
// e.g. STEAM_0:1:198780133 and [U:1:397560267].
func Parse32(steamID string) (uint32, error) {
	if n, ok := strings.CutPrefix(steamID, "[U:1:"); ok {
		if n, ok = strings.CutSuffix(n, "]"); !ok {
			return 0, fmt.Errorf("SteamID %q not well formed", steamID)
		}

		id, err := strconv.ParseUint(n, 10, 32)
		if err != nil {
			return 0, fmt.Errorf("SteamID %q not well formed: %w", steamID, err)
		}

		return uint32(id), nil
	}

	rest, ok := strings.CutPrefix(steamID, "STEAM_")
	parts := strings.Split(rest, ":")

	if !ok || len(parts) != 3 || len(parts[0]) != 1 || parts[0][0] < '0' || parts[0][0] > '5' {
		return 0, fmt.Errorf("SteamID %q not well formed", steamID)
	}

	y, err := strconv.ParseUint(parts[1], 10, 1)
	if err != nil {
		return 0, fmt.Errorf("SteamID %q not well formed: %w", steamID, err)
	}

	z, err := strconv.ParseUint(parts[2], 10, 31)
	if err != nil {
		return 0, fmt.Errorf("SteamID %q not well formed: %w", steamID, err)
	}

	return uint32(z<<1 | y), nil
}

const individualIdentifier = 0x0110000100000000

// To64 converts a 32-bit account ID to a SteamID64.
func To64(steamID32 uint32) uint64 {
	return individualIdentifier + uint64(steamID32)
}

// To32 converts a SteamID64 to a 32-bit account ID.
func To32(steamID64 uint64) uint32 {
	return uint32(steamID64 - individualIdentifier)
}
