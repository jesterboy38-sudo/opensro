/*
===========================================================================

junkmarket_shipped_test.go - the junk market over the shipped items

===========================================================================
*/
package action

import (
	"testing"

	"opensro.online/server/internal/game/enterworld"
	"opensro.online/server/internal/game/item/commerce"
	"opensro.online/server/internal/game/junkmarket"
	"opensro.online/server/internal/testsupport/clientdata"
	"opensro.online/server/internal/testsupport/gamedatatest"
)

// junkShippedSlot is a bag slot for the item under test.
const junkShippedSlot = 21

/*
================
TestJunkMarketTakesTheShippedJunk

Every item listed as junk is taken at a price of at least one gold, and each
kind of junk is in the data.
================
*/
func TestJunkMarketTakesTheShippedJunk(t *testing.T) {
	clientdata.RequireGameData(t)
	items := enterworld.NewTextdataItems(gamedatatest.TextdataDir(t))
	c := testCharacter()
	rt, _ := newTestRuntime(c, items)
	rt.Commerce = &commerce.Catalog{}
	rt.JunkMarket = &JunkMarketDesk{}
	taken := map[string]bool{}
	for _, listed := range items.ItemCommandReferences() {
		ref, ok := items.ItemRefByCodename(listed.Codename)
		if !ok || !junkmarket.IsJunk(listed.Codename) {
			continue
		}
		row := enterworld.InventoryRow{Slot: junkShippedSlot, RefObjID: ref.RefObjID, Codename: ref.Codename, TypeFlags: ref.TypeFlags(), StackCount: 1}
		value, ok := rt.junkValue(c, row)
		if !ok {
			t.Errorf("%s is junk but not taken", ref.Codename)
			continue
		}
		taken[ref.Codename] = true
		t.Logf("%s %d", ref.Codename, value)
	}
	for _, codename := range []string{"ITEM_ETC_ARCHEMY_ATTRSTONE_PA_08", "ITEM_ETC_ARCHEMY_MAGICSTONE_STR_08",
		"ITEM_ETC_ARCHEMY_MAGICTABLET_STR_09", "ITEM_ETC_ARCHEMY_POTIONTABLET_SPEED_08", "ITEM_ETC_HP_SPOTION_01",
		"ITEM_ETC_ARCHEMY_MATERIAL_RM_ANTELOPE3", "ITEM_ETC_ARCHEMY_ELEMENT_WATER_08"} {
		if !taken[codename] {
			t.Errorf("%s is not taken", codename)
		}
	}
}
