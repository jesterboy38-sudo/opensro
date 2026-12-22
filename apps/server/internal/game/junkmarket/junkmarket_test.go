/*
===========================================================================

junkmarket_test.go - which items are junk, the settings and the graph

===========================================================================
*/
package junkmarket

import (
	"slices"
	"testing"

	"opensro.online/server/internal/domain"
)

/*
================
TestStockOf
================
*/
func TestStockOf(t *testing.T) {
	t.Parallel()
	for codename, want := range map[string]string{
		"ITEM_ETC_AMMO_ARROW_01":                     StockArrows,
		"ITEM_ETC_AMMO_ARROW_01_DEF":                 "",
		"ITEM_ETC_AMMO_BOLT_01":                      StockBolts,
		"ITEM_ETC_AMMO_BOLT_01_DEF":                  "",
		"ITEM_ETC_ARCHEMY_ATTRSTONE_PA_08":           StockStones,
		"ITEM_ETC_ARCHEMY_ATTRSTONE_PASTR_10":        StockStones,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_STR_01":         StockStones,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_EVADE_BLOCK_09": StockStones,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_LUCK_09":        "",
		"ITEM_ETC_ARCHEMY_MAGICSTONE_SOLID_10":       "",
		"ITEM_ETC_ARCHEMY_MAGICSTONE_ATHANASIA_09":   "",
		"ITEM_ETC_ARCHEMY_MAGICSTONE_ASTRAL_09":      "",
		"ITEM_ETC_ARCHEMY_MAGICSTONE_STR":            "",
		"ITEM_ETC_ARCHEMY_REINFORCE_RECIPE_WEAPON_B": "",
		"ITEM_ETC_ARCHEMY_ATTRTABLET_PA_08":          "",
		"ITEM_CH_BLADE_01_A":                         "",
		"":                                           "",
	} {
		if got := StockOf(codename); got != want {
			t.Errorf("StockOf(%q) = %q, want %q", codename, got, want)
		}
	}
}

/*
================
TestParseRules
================
*/
func TestParseRules(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]Rules{
		"":                      {Start: 1, Depths: defaultDepths, FeePercent: 5},
		"fee=2":                 {Start: 1, Depths: defaultDepths, FeePercent: 2},
		" bolts=9000, start=4 ": {Start: 4, Depths: [stockCount]int64{25_000, 9000, 1_500_000}, FeePercent: 5},
		"gold=1":                {Start: 1, Depths: defaultDepths, FeePercent: 5, GoldBuys: true},
		"start=2,arrows=5000,bolts=6000,stones=7000,fee=0,gold=0": {Start: 2, Depths: [stockCount]int64{5000, 6000, 7000}},
	} {
		if got, err := ParseRules(text); err != nil || got != want {
			t.Errorf("ParseRules(%q) = %+v, %v", text, got, err)
		}
	}
	for _, text := range []string{"fee", "fee=x", "fee=51", "fee=-1", "start=0", "stones=1", "stones=9e9", "depth=5000", "gold=2", "gold=on", "fee=1,fee=2", "tax=1", ","} {
		if got, err := ParseRules(text); err == nil {
			t.Errorf("ParseRules(%q) = %+v, want an error", text, got)
		}
	}
}

/*
================
TestOpening

Each stock opens at its own depth.
================
*/
func TestOpening(t *testing.T) {
	t.Parallel()
	rules, err := ParseRules("start=3,arrows=4000,stones=8000")
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.JunkStock{
		{Division: "a", Key: StockArrows, Start: 3, Depth: 4000},
		{Division: "a", Key: StockBolts, Start: 3, Depth: 25_000},
		{Division: "a", Key: StockStones, Start: 3, Depth: 8000},
	}
	if got := rules.Opening("a"); !slices.Equal(got, want) {
		t.Fatalf("opened %+v, want %+v", got, want)
	}
}

/*
================
TestGraphOf
================
*/
func TestGraphOf(t *testing.T) {
	t.Parallel()
	const now = 100 * BarMs
	bars := []domain.JunkBar{{AtMs: 97 * BarMs, Price: 150, Volume: 10}, {AtMs: 98 * BarMs, Price: 300, Volume: 20}}
	graph := GraphOf(bars, 1, 280, now, BarMs, 5)
	// A bar's price stands from its end on; the last point is live.
	if want := []int64{100, 100, 150, 300, 280}; !slices.Equal(graph, want) {
		t.Fatalf("points %v, want %v", graph, want)
	}
	// The bar before the range is where the range starts.
	if got := GraphOf(bars[:1], 1, 150, now+50*BarMs, BarMs, 3); !slices.Equal(got, []int64{150, 150, 150}) {
		t.Fatalf("a quiet range drew %v", got)
	}
	if got := VolumeSince(bars, 98*BarMs); got != 20 {
		t.Fatalf("volume %d", got)
	}
}
