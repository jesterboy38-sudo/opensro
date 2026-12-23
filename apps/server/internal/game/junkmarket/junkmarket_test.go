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
TestIsJunk
================
*/
func TestIsJunk(t *testing.T) {
	t.Parallel()
	for codename, want := range map[string]bool{
		"ITEM_ETC_AMMO_ARROW_01":                     false,
		"ITEM_ETC_AMMO_BOLT_01":                      false,
		"ITEM_ETC_ARCHEMY_ATTRSTONE_PA_08":           true,
		"ITEM_ETC_ARCHEMY_ATTRSTONE_PASTR_10":        true,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_STR_01":         true,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_EVADE_BLOCK_09": true,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_LUCK_09":        false,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_SOLID_10":       false,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_ATHANASIA_09":   false,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_ASTRAL_09":      false,
		"ITEM_ETC_ARCHEMY_MAGICSTONE_STR":            false,
		"ITEM_ETC_ARCHEMY_REINFORCE_RECIPE_WEAPON_B": false,
		"ITEM_ETC_ARCHEMY_ATTRTABLET_PA_08":          true,
		"ITEM_ETC_ARCHEMY_MAGICTABLET_STR_09":        true,
		"ITEM_ETC_ARCHEMY_MATERIAL_RM_ANTELOPE3":     true,
		"ITEM_ETC_ARCHEMY_ELEMENT_WATER_08":          true,
		"ITEM_ETC_ARCHEMY_RONDO_02":                  false,
		"ITEM_ETC_ARCHEMY_MAGICTABLET_LUCK_09":       false,
		"ITEM_ETC_ARCHEMY_POTIONTABLET_SPEED_05":     true,
		"ITEM_ETC_ALL_SPOTION_01":                    true,
		"ITEM_ETC_HP_POTION_05":                      false,
		"ITEM_FORT_TABLET_HANGA_GOLD":                false,
		"ITEM_CH_BLADE_01_A":                         false,
		"":                                           false,
	} {
		if got := IsJunk(codename); got != want {
			t.Errorf("IsJunk(%q) = %t, want %t", codename, got, want)
		}
	}
}

/*
================
TestTownOf
================
*/
func TestTownOf(t *testing.T) {
	t.Parallel()
	for codename, want := range map[string]string{
		"NPC_CH_SMITH": Jangan, "NPC_WC_POTION": Donwhang, "NPC_KT_ACCESSORY": Hotan, "NPC_CA_ARMOR": Samarkand,
		"NPC_EU_SMITH": Constantinople, "NPC_TD_THIEF_BUY": "", "NPC_TK_SPECIAL": "", "": "",
	} {
		if got := TownOf(codename); got != want {
			t.Errorf("TownOf(%q) = %q, want %q", codename, got, want)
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
	normal := Rules{Start: 1, Depth: 10_000_000, FeePercent: 5, CutPercent: 5, GrowthPercent: 10}
	with := func(change func(*Rules)) Rules {
		rules := normal
		change(&rules)
		return rules
	}
	for text, want := range map[string]Rules{
		"":                      normal,
		"fee=2":                 with(func(r *Rules) { r.FeePercent = 2 }),
		" depth=9000, start=4 ": with(func(r *Rules) { r.Start, r.Depth = 4, 9000 }),
		"gold=1":                with(func(r *Rules) { r.GoldBuys = true }),
		"start=2,depth=5000,fee=0,cut=0,growth=100,gold=0": {Start: 2, Depth: 5000, GrowthPercent: 100},
	} {
		if got, err := ParseRules(text); err != nil || got != want {
			t.Errorf("ParseRules(%q) = %+v, %v", text, got, err)
		}
	}
	for _, text := range []string{"fee", "fee=x", "fee=51", "fee=-1", "start=0", "depth=1", "depth=9e9", "arrows=5000", "cut=21", "growth=0", "gold=2", "gold=on", "fee=1,fee=2", "tax=1", ","} {
		if got, err := ParseRules(text); err == nil {
			t.Errorf("ParseRules(%q) = %+v, want an error", text, got)
		}
	}
}

/*
================
TestStocksOf

A town stands for itself and the index for every town the rules open.
================
*/
func TestStocksOf(t *testing.T) {
	t.Parallel()
	opened := Rules{Start: 3, Depth: 4000}.Opening("a")
	all := StocksOf(domain.JunkIndex)
	if len(all) != len(opened) {
		t.Fatalf("the index holds %v of %+v", all, opened)
	}
	for i, stock := range opened {
		if want := (domain.JunkStock{Division: "a", Key: all[i], Start: 3, Depth: 4000}); stock != want {
			t.Errorf("opened %+v, want %+v", stock, want)
		}
		if own := StocksOf(stock.Key); len(own) != 1 || own[0] != stock.Key {
			t.Errorf("StocksOf(%q) = %v", stock.Key, own)
		}
	}
	if got := StocksOf("arrows"); got != nil {
		t.Errorf("an unknown stock stands for %v", got)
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
	if got := AverageGraph([][]int64{graph, {300, 100, 150, 100, 1}}); !slices.Equal(got, []int64{200, 100, 150, 200, 140}) {
		t.Fatalf("averaged %v", got)
	}
	if got := VolumeSince(bars, 98*BarMs); got != 20 {
		t.Fatalf("volume %d", got)
	}
}
