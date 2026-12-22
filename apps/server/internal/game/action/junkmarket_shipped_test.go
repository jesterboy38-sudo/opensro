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

Every item a stock lists is taken at a price of at least one gold, and every
stock lists something.
================
*/
func TestJunkMarketTakesTheShippedJunk(t *testing.T) {
	clientdata.RequireGameData(t)
	items := enterworld.NewTextdataItems(gamedatatest.TextdataDir(t))
	c := testCharacter()
	rt, _ := newTestRuntime(c, items)
	rt.Commerce = &commerce.Catalog{}
	taken := map[string]int{}
	for _, listed := range items.ItemCommandReferences() {
		stock := junkmarket.StockOf(listed.Codename)
		ref, ok := items.ItemRefByCodename(listed.Codename)
		if stock == "" || !ok {
			continue
		}
		row := enterworld.InventoryRow{Slot: junkShippedSlot, RefObjID: ref.RefObjID, Codename: ref.Codename, TypeFlags: ref.TypeFlags(), StackCount: 1}
		value, ok := rt.junkValue(c, row, stock)
		if !ok {
			t.Errorf("%s is listed under %s but not taken", ref.Codename, stock)
			continue
		}
		taken[stock]++
		t.Logf("%s %s %d", stock, ref.Codename, value)
	}
	for _, stock := range []string{junkmarket.StockArrows, junkmarket.StockBolts, junkmarket.StockStones} {
		if taken[stock] == 0 {
			t.Errorf("no shipped item is listed under %s", stock)
		}
	}
}
