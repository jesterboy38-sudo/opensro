/*
===========================================================================

npcjunkmarket.go - the Gori who stands in Constantinople for the junk market

Port-only, custom (SRO_JUNK_MARKET, game/junkmarket). The later server's nest
table places Exchanger Gori in four of the five towns (npcmagicpop.go).
Constantinople has a stock in his market like the others, so while the market
is on he stands there too, with everything he does elsewhere. Off, the world
is exactly the native one.

===========================================================================
*/
package simulation

import (
	"os"

	"opensro.online/server/internal/game/junkmarket"
)

// junkMarketOperatorGID follows Gori's band of native stands.
const junkMarketOperatorGID = magicPopOperatorGIDBase + uint32(len(magicPopOperatorPlacements))

// junkMarketOperatorStand is open ground north of the town's centre, before
// the weapon smith (INFERENCE, port-only: no source places him here).
// movement's junkmarket_stand_test.go holds it to the shipped ground.
var junkMarketOperatorStand = Spawn{RegionID: 26959, X: 700, Y: 83.7, Z: 1300}

// junkMarketNPCHeadings faces him the way the smith behind him looks, to the
// centre.
var junkMarketNPCHeadings = map[npcHeadingKey]uint16{
	{magicPopOperatorCodename, 26959, 7000, 837, 13000}: 49333,
}

/*
================
appendJunkMarketOperator
================
*/
func appendJunkMarketOperator(roster []NpcDef, refs map[uint32]npcWorldRef, lookups worldNpcLookups) []NpcDef {
	if !junkmarket.Enabled(os.Getenv(junkmarket.Env)) {
		return roster
	}
	for _, ref := range refs {
		if ref.codename == magicPopOperatorCodename {
			return append(roster, newWorldNpc(ref, junkMarketOperatorGID, junkMarketOperatorStand, lookups))
		}
	}
	return roster
}
