/*
===========================================================================

junkmarket_stand_test.go - the port-only Gori of Constantinople stands on open
ground (SRO_JUNK_MARKET, simulation npcjunkmarket.go)

===========================================================================
*/
package movement

import (
	"math"
	"testing"

	"opensro.online/server/internal/game/junkmarket"
	"opensro.online/server/internal/game/world/monster"
	"opensro.online/server/internal/game/world/simulation"
	"opensro.online/server/internal/testsupport/clientdata"
	"opensro.online/server/internal/testsupport/gamedatatest"
)

const (
	junkStandRegion = 26959
	// The clear ground asked for around him, and how far his authored height
	// may be off the ground.
	junkStandClear  = 45.0
	junkStandHeight = 1.0
)

/*
================
TestShippedJunkMarketStandIsOpen

He joins the roster only with the switch, once, at the height of the ground,
and players reach him from every side and from the town's warehouse keeper.
================
*/
func TestShippedJunkMarketStandIsOpen(t *testing.T) {
	clientdata.RequireNativeGameData(t)
	root, err := clientdata.ClientPublicRoot()
	if err != nil {
		t.Fatal(err)
	}
	stands := func() (stand, keeper simulation.Spawn, count int) {
		for _, npc := range simulation.LoadNpcWorldRoster(gamedatatest.TextdataDir(t)) {
			switch {
			case npc.Codename == "NPC_EU_WAREHOUSE":
				keeper = npc.Spawn
			case npc.Codename == "NPC_CH_GACHA_OPERATOR" && npc.Spawn.RegionID == junkStandRegion:
				stand, count = npc.Spawn, count+1
			}
		}
		return stand, keeper, count
	}
	t.Setenv(junkmarket.Env, "off")
	if _, _, count := stands(); count != 0 {
		t.Fatal("the native world has a Gori in Constantinople")
	}
	t.Setenv(junkmarket.Env, "on")
	stand, keeper, count := stands()
	if count != 1 {
		t.Fatalf("%d Goris in Constantinople", count)
	}
	v := NewWaterValidator(root)
	at := func(x, z float64) monster.Pose {
		y, open := v.WalkableSpawnHeightAt(junkStandRegion, x, stand.Y, z)
		if !open {
			t.Fatalf("no ground to stand on at %.0f, %.0f", x, z)
		}
		return monster.Pose{RegionID: junkStandRegion, X: x, Y: y, Z: z}
	}
	here := at(stand.X, stand.Z)
	if math.Abs(here.Y-stand.Y) > junkStandHeight {
		t.Fatalf("he stands at %.2f, the ground is at %.2f", stand.Y, here.Y)
	}
	from := []monster.Pose{at(keeper.X, keeper.Z)}
	for angle := 0.0; angle < 2*math.Pi; angle += math.Pi / 4 {
		from = append(from, at(stand.X+junkStandClear*math.Cos(angle), stand.Z+junkStandClear*math.Sin(angle)))
	}
	for _, pose := range from {
		if !v.MonsterChordClear(pose, here) {
			t.Errorf("the way from %.0f, %.0f is blocked", pose.X, pose.Z)
		}
	}
}
