/*
===========================================================================

junkmarket_test.go - Gori's junk market driven by the requests a client sends

Port-only, custom (SRO_JUNK_MARKET). The runtime sits on a real store, so a
trade's gold, bag and shares are the committed ones.

===========================================================================
*/
package action

import (
	"encoding/json"
	"fmt"
	"testing"

	"opensro.online/server/internal/data/store"
	"opensro.online/server/internal/domain"
	"opensro.online/server/internal/game/enterworld"
	"opensro.online/server/internal/game/item/commerce"
	"opensro.online/server/internal/game/item/wire"
	"opensro.online/server/internal/game/junkmarket"
	"opensro.online/server/internal/game/world/simulation"
)

const (
	junkTestPebble = "ITEM_ETC_ARCHEMY_ATTRSTONE_PA_01"
	junkTestStone  = "ITEM_ETC_ARCHEMY_MAGICSTONE_STR_01"
	junkTestLuck   = "ITEM_ETC_ARCHEMY_MAGICSTONE_LUCK_01"
	junkTestGold   = int64(50_000_000)
	// The shop prices of an attribute stone and of a magic stone.
	junkTestPebblePrice = 2
	junkTestStonePrice  = 500
	// What the free junk of the fixture is worth.
	junkTestValue = 300*junkTestPebblePrice + 3*junkTestStonePrice
)

/*
================
junkMarketFixture

A character beside Gori, who also sells shares for gold, with two stacks of attribute stones, a magic stone, a Luck stone and
a bound stack of attribute stones, in a shard whose market has just opened.
================
*/
func junkMarketFixture(t *testing.T) (*Runtime, *enterworld.Character, *store.Store) {
	t.Helper()
	items := testItems()
	add := func(id uint32, code string, kind [4]int64, price float64) *enterworld.ItemRef {
		items[code] = &enterworld.ItemRef{RefObjID: id, Codename: code, TypeIDs: kind,
			NativeFields: enterworld.NewNativeFields(map[string]float64{"sellPrice": price, "canSell": 1, "maxStack": 250})}
		return items[code]
	}
	pebble := add(6201, junkTestPebble, [4]int64{3, 3, 11, 2}, junkTestPebblePrice)
	stone := add(6202, junkTestStone, [4]int64{3, 3, 11, 1}, junkTestStonePrice)
	luck := add(6203, junkTestLuck, [4]int64{3, 3, 11, 1}, junkTestStonePrice)
	row := func(slot int64, ref *enterworld.ItemRef, count int64) enterworld.InventoryRow {
		return enterworld.InventoryRow{Slot: slot, RefObjID: ref.RefObjID, Codename: ref.Codename, TypeFlags: ref.TypeFlags(),
			StackCount: count, VarianceBits: "0"}
	}
	bound := row(26, pebble, 100)
	bound.CharacterBound = true
	seed, gold := testCharacter(), junkTestGold
	seed.Gold = &gold
	// Slot 7 is worn equipment: what lies there is not in the bag.
	seed.MissionInventory = []enterworld.InventoryRow{row(7, pebble, 250), row(21, pebble, 250), row(22, pebble, 50),
		row(23, stone, 3), row(24, luck, 1), bound}

	authority, err := store.Open(t.TempDir(), store.Options{DefaultSkills: doorSkillSeeder})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(authority.Close)
	if err := authority.CreateCharacter(testDivision, "test-account", seed); err != nil {
		t.Fatal(err)
	}
	c := authority.Characters().CharactersForDivision(testDivision)[0]
	rules, err := junkmarket.ParseRules("gold=1")
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.OpenJunkStocks(rules.Opening(testDivision)); err != nil {
		t.Fatal(err)
	}
	rt, _ := newTestRuntime(c, items)
	rt.Commerce = &commerce.Catalog{}
	rt.JunkMarket = &JunkMarketDesk{Store: authority, Rules: rules}
	rt.NpcSpawn = enterworld.NpcSpawnConfig{Enabled: true, AtPlayer: true}
	rt.NpcRoster[0].Codename = gachaOperatorCodename
	return rt, c, authority
}

/*
================
junkAsk

Sends one request as the client words it and returns the answer and every
frame that came with it.
================
*/
func junkAsk(t *testing.T, rt *Runtime, c *enterworld.Character, request junkRequest) (junkAnswer, []wire.Frame) {
	t.Helper()
	request.Npc = rt.NpcRoster[0].ObjectID
	if request.Stock == "" {
		request.Stock = junkmarket.Jangan
	}
	request.Range = junkmarket.RangeDay
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return junkAnswerOf(t, rt.HandleJunkMarket(testDivision, c, payload))
}

/*
================
junkAnswerOf
================
*/
func junkAnswerOf(t *testing.T, result OpResult) (junkAnswer, []wire.Frame) {
	t.Helper()
	last := result.Frames[len(result.Frames)-1]
	var answer junkAnswer
	if err := json.Unmarshal(last.Payload, &answer); err != nil || last.Opcode != opJunkMarket {
		t.Fatalf("answer %x %s: %v", last.Opcode, last.Payload, err)
	}
	return answer, result.Frames
}

/*
================
junkSettle

Quotes a trade and confirms it as quoted.
================
*/
func junkSettle(t *testing.T, rt *Runtime, c *enterworld.Character, kind string, amount int64) (junkAnswer, []wire.Frame) {
	t.Helper()
	quoted, _ := junkAsk(t, rt, c, junkRequest{Op: junkOpQuote, Kind: kind, Amount: amount})
	if !quoted.OK {
		t.Fatalf("%s quote refused: %s", kind, quoted.Error)
	}
	settled, frames := junkAsk(t, rt, c, junkRequest{Op: junkOpTrade, Kind: kind, Amount: amount,
		Version: quoted.Quote.Version, Expect: quoted.Quote.Gold})
	if !settled.OK {
		t.Fatalf("%s refused: %s", kind, settled.Error)
	}
	if *settled.Trade != *quoted.Quote {
		t.Fatalf("%s settled %+v, quoted %+v", kind, *settled.Trade, *quoted.Quote)
	}
	return settled, frames
}

/*
================
TestJunkMarketTradesAsQuoted

Deposit, buy and cash out: each settles at its quote, the bag and the gold
follow, and only the junk that is free to sell leaves the bag.
================
*/
func TestJunkMarketTradesAsQuoted(t *testing.T) {
	t.Parallel()
	rt, c, _ := junkMarketFixture(t)
	view, _ := junkAsk(t, rt, c, junkRequest{Op: junkOpView})
	opened := view.View.Stocks[0]
	if opened.Price != domain.JunkPriceScale || opened.Pot != 0 {
		t.Fatalf("the town before any trade: %+v", opened)
	}
	if view.View.Items != 303 || view.View.Value != junkTestValue {
		t.Fatalf("the bag's junk counted as %d worth %d", view.View.Items, view.View.Value)
	}

	rows := len(c.MissionInventory)
	settled, frames := junkSettle(t, rt, c, domain.JunkDeposit, 0)
	if len(c.MissionInventory) != rows-3 || goldOfT(t, c) != junkTestGold {
		t.Fatalf("the deposit left %d rows, %d gold", len(c.MissionInventory), goldOfT(t, c))
	}
	for i, slot := range []byte{21, 22, 23} {
		if want := wire.EncodeGroundDropResult(slot); string(frames[i].Payload) != string(want) {
			t.Fatalf("frame %d is %x, want slot %d emptied", i, frames[i].Payload, slot)
		}
	}
	if held := settled.View.Stocks[0]; settled.View.Items != 0 || held.Shares == 0 || held.Cost != junkTestValue {
		t.Fatalf("after the deposit: %+v", held)
	}

	settled, _ = junkSettle(t, rt, c, domain.JunkBuy, 10_000_000)
	held := settled.View.Stocks[0]
	if held.Price <= opened.Price || goldOfT(t, c) != junkTestGold-settled.Trade.Gold || held.Worth >= held.Cost {
		t.Fatalf("after the buy: %+v, %d gold", held, goldOfT(t, c))
	}
	before := goldOfT(t, c)
	settled, _ = junkSettle(t, rt, c, domain.JunkSell, held.Shares)
	if got := goldOfT(t, c) - before; got != held.Worth || settled.Trade.Fee < 1 {
		t.Fatalf("the cash-out paid %d of a shown %d (fee %d)", got, held.Worth, settled.Trade.Fee)
	}
	if points := settled.View.Graph.Points; points[len(points)-1] != settled.View.Stocks[0].Price {
		t.Fatalf("the graph ends at %d, the price is %d", points[len(points)-1], settled.View.Stocks[0].Price)
	}
}

/*
================
TestJunkMarketRefusesShopGoods

An item an NPC of the shard sells is not taken, whatever the currency; the
rest of the bag still is.
================
*/
func TestJunkMarketRefusesShopGoods(t *testing.T) {
	t.Parallel()
	const smithTab = 77
	rt, c, _ := junkMarketFixture(t)
	pebble, _ := rt.deps.ItemReferences().ItemRefByCodename(junkTestPebble)
	rt.Commerce.Tabs = map[int32][]commerce.Offer{smithTab: {{Ref: pebble, Price: 2_000_000, Currency: commerce.PaymentHonor}}}
	smith := rt.NpcRoster[0]
	smith.Codename = "NPC_CH_SMITH"
	smith.NpcTalkStoreGroups = []simulation.NpcTalkStoreGroup{{Tabs: []simulation.NpcTalkStoreTab{{TabID: smithTab}}}}
	rt.NpcRoster = append(rt.NpcRoster, smith)
	rows := len(c.MissionInventory)
	settled, _ := junkSettle(t, rt, c, domain.JunkDeposit, 0)
	if cost := settled.View.Stocks[0].Cost; cost != 3*junkTestStonePrice || len(c.MissionInventory) != rows-1 {
		t.Fatalf("the deposit was worth %d and left %d of %d rows", cost, len(c.MissionInventory), rows)
	}
}

/*
================
TestJunkMarketRefusals

Every refusal leaves the gold and the bag alone.
================
*/
func TestJunkMarketRefusals(t *testing.T) {
	t.Parallel()
	rt, c, _ := junkMarketFixture(t)
	bag := fmt.Sprint(c.MissionInventory)
	for _, test := range []struct {
		name string
		want string
		junkRequest
	}{
		{"more gold than carried", junkRefusedFunds, junkRequest{Op: junkOpQuote, Kind: domain.JunkBuy, Amount: junkTestGold + 1}},
		{"no gold", junkRefusedAmount, junkRequest{Op: junkOpQuote, Kind: domain.JunkBuy}},
		{"shares nobody has", junkRefusedShares, junkRequest{Op: junkOpQuote, Kind: domain.JunkSell, Amount: 1}},
		{"too little gold", junkRefusedAmount, junkRequest{Op: junkOpQuote, Kind: domain.JunkBuy, Amount: 3}},
		{"nothing to sell out of", junkRefusedShares, junkRequest{Op: junkOpQuote, Kind: domain.JunkSell, Amount: 1, Stock: domain.JunkIndex}},
		{"unquoted buy", junkRefusedMoved, junkRequest{Op: junkOpTrade, Kind: domain.JunkBuy, Amount: 100}},
		{"unquoted shares", junkRefusedShares, junkRequest{Op: junkOpTrade, Kind: domain.JunkSell, Amount: 5, Version: 1}},
		{"claimed value", junkRefusedMoved, junkRequest{Op: junkOpTrade, Kind: domain.JunkDeposit, Version: 1, Expect: 9_000_000}},
		{"below zero", junkRefusedRequest, junkRequest{Op: junkOpTrade, Kind: domain.JunkBuy, Amount: -5, Version: 1}},
		{"unknown kind", junkRefusedRequest, junkRequest{Op: junkOpTrade, Kind: "short", Amount: 5, Version: 1}},
		{"unknown stock", junkRefusedRequest, junkRequest{Op: junkOpView, Stock: "arrows"}},
	} {
		if answer, _ := junkAsk(t, rt, c, test.junkRequest); answer.OK || answer.Error != test.want {
			t.Errorf("%s: %+v, want %s", test.name, answer, test.want)
		}
	}
	for _, payload := range []string{"", "{}", `{"op":"view","stock":"jangan","range":"day","price":1}`, `{"op":"view","stock":"jangan","range":"day"} 1`} {
		if answer, _ := junkAnswerOf(t, rt.HandleJunkMarket(testDivision, c, []byte(payload))); answer.Error != junkRefusedRequest {
			t.Errorf("%q answered %+v", payload, answer)
		}
	}
	if goldOfT(t, c) != junkTestGold || fmt.Sprint(c.MissionInventory) != bag {
		t.Fatal("a refusal changed the character")
	}
}

/*
================
TestJunkMarketGoldClosed

With gold closed no share is bought, neither by a quote nor by a trade that
was quoted before; junk still goes in and shares still cash out.
================
*/
func TestJunkMarketGoldClosed(t *testing.T) {
	t.Parallel()
	rt, c, _ := junkMarketFixture(t)
	buy := junkRequest{Op: junkOpQuote, Kind: domain.JunkBuy, Amount: 1000}
	quoted, _ := junkAsk(t, rt, c, buy)
	if !quoted.OK {
		t.Fatalf("the open market answered %+v", quoted)
	}
	rt.JunkMarket.Rules.GoldBuys = false
	trade := buy
	trade.Op, trade.Version, trade.Expect = junkOpTrade, quoted.Quote.Version, quoted.Quote.Gold
	for _, request := range []junkRequest{buy, trade} {
		if answer, _ := junkAsk(t, rt, c, request); answer.OK || answer.Error != junkRefusedClosed {
			t.Fatalf("%s answered %+v", request.Op, answer)
		}
	}
	if goldOfT(t, c) != junkTestGold {
		t.Fatalf("a refused buy left %d gold", goldOfT(t, c))
	}
	settled, _ := junkSettle(t, rt, c, domain.JunkDeposit, 0)
	if settled.View.GoldBuys {
		t.Fatal("the view offers a closed door")
	}
	settled, _ = junkSettle(t, rt, c, domain.JunkSell, settled.View.Stocks[0].Shares)
	if settled.View.Stocks[0].Shares != 0 || goldOfT(t, c) <= junkTestGold {
		t.Fatalf("the cash-out left %+v, %d gold", settled.View.Stocks[0], goldOfT(t, c))
	}
}

/*
================
TestJunkMarketNeedsGori

Another NPC, and a switch that is off, both refuse a trade.
================
*/
func TestJunkMarketNeedsGori(t *testing.T) {
	t.Parallel()
	rt, c, _ := junkMarketFixture(t)
	buy := junkRequest{Op: junkOpQuote, Kind: domain.JunkBuy, Amount: 100}
	rt.NpcRoster[0].Codename = simulation.DefaultNpcRoster()[0].Codename
	if answer, _ := junkAsk(t, rt, c, buy); answer.Error != junkRefusedFar {
		t.Fatalf("another NPC answered %+v", answer)
	}
	rt.NpcRoster[0].Codename = gachaOperatorCodename
	rt.JunkMarket = nil
	if answer, _ := junkAsk(t, rt, c, buy); answer.Error != junkRefusedUnavailable {
		t.Fatalf("a market that is off answered %+v", answer)
	}
}

/*
================
TestJunkMarketIndex

A deposit on the index splits the bag over every town, shows as the sum of
them, and one cash-out sells it all.
================
*/
func TestJunkMarketIndex(t *testing.T) {
	t.Parallel()
	rt, c, _ := junkMarketFixture(t)
	towns := len(junkmarket.Stocks)
	ask := func(kind string) (junkAnswer, junkAnswer) {
		t.Helper()
		request := junkRequest{Op: junkOpQuote, Kind: kind, Stock: domain.JunkIndex, Amount: 1}
		quoted, _ := junkAsk(t, rt, c, request)
		if !quoted.OK {
			t.Fatalf("%s: %+v", kind, quoted)
		}
		request.Op, request.Version, request.Expect = junkOpTrade, quoted.Quote.Version, quoted.Quote.Gold
		settled, _ := junkAsk(t, rt, c, request)
		if !settled.OK || *settled.Trade != *quoted.Quote {
			t.Fatalf("%s settled %+v, quoted %+v", kind, settled, *quoted.Quote)
		}
		return quoted, settled
	}
	_, settled := ask(domain.JunkDeposit)
	rows := settled.View.Stocks
	if len(rows) != towns+1 || rows[towns].Key != domain.JunkIndex || rows[towns].Cost != junkTestValue || rows[towns].Pot != junkTestValue {
		t.Fatalf("the index after the deposit: %+v", rows)
	}
	for _, row := range rows[:towns] {
		if row.Cost != junkTestValue/int64(towns) || row.Shares == 0 {
			t.Fatalf("a town's part: %+v", row)
		}
	}
	before := goldOfT(t, c)
	_, settled = ask(domain.JunkSell)
	if got := goldOfT(t, c) - before; got != rows[towns].Worth || settled.View.Stocks[towns].Shares != 0 || settled.View.Stocks[towns].Pot != 0 {
		t.Fatalf("selling out paid %d of a shown %d, left %+v", got, rows[towns].Worth, settled.View.Stocks[towns])
	}
}

/*
================
TestShopSalesEarnForTheTown

A purchase pays the town's stock its part of the price as paid. A sale, a
buyback, an NPC outside the towns and trade goods pay nothing.
================
*/
func TestShopSalesEarnForTheTown(t *testing.T) {
	t.Parallel()
	const merchant = "NPC_KT_POTION"
	rt, c := merchantFixture(t)
	authority, err := store.Open(t.TempDir(), store.Options{DefaultSkills: doorSkillSeeder})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(authority.Close)
	rules, _ := junkmarket.ParseRules("")
	if err := authority.OpenJunkStocks(rules.Opening(testDivision)); err != nil {
		t.Fatal(err)
	}
	earned := func() (hotan, everywhere int64) {
		stocks, err := authority.JunkStocks(testDivision)
		if err != nil {
			t.Fatal(err)
		}
		for _, stock := range stocks {
			everywhere += stock.Reserve
		}
		return stocks[junkmarket.Hotan].Reserve, everywhere
	}
	rt.NpcRoster[0].Codename = merchant
	purchase := wire.ItemMoveRequest{MovementType: 8, NpcGID: 17, ShopSlot: 2, Quantity: 70}
	trade(t, rt, c, purchase)
	rt.JunkMarket = &JunkMarketDesk{Store: authority, Rules: rules}
	if _, all := earned(); all != 0 {
		t.Fatalf("a market that is off earned %d", all)
	}
	before := goldOf(c)
	purchase.Quantity = 10
	trade(t, rt, c, purchase)
	want := int64(before-goldOf(c)) * rules.CutPercent / 100
	if hotan, all := earned(); want == 0 || hotan != want || all != want {
		t.Fatalf("the purchase earned %d, %d everywhere, want %d", hotan, all, want)
	}
	trade(t, rt, c, wire.ItemMoveRequest{MovementType: 9, NpcGID: 17, SourceSlot: 13, Quantity: 20})
	if len(c.Buyback) != 1 {
		t.Fatalf("the sale left %d buybacks", len(c.Buyback))
	}
	buyback(t, rt, c, 17, c.Buyback[0].ID)
	rt.NpcRoster[0].Codename = "NPC_TD_THIEF_SELL"
	purchase.Quantity = 1
	trade(t, rt, c, purchase)
	if _, all := earned(); all != want {
		t.Fatalf("a sale, its buyback or the thief den earned: %d, want %d", all, want)
	}
}

/*
================
TestTradeGoodsEarnNothing

A caravan's cargo sells again, so buying it is no spending in the town.
================
*/
func TestTradeGoodsEarnNothing(t *testing.T) {
	t.Parallel()
	rt, c := traderFixture(t, false)
	c.Job.Alias = "Buyer"
	ref, _ := rt.deps.ItemReferences().ItemRefByCodename(c.MissionInventory[1].Codename)
	rt.Commerce.Tabs[1] = []commerce.Offer{{Slot: 2, Ref: ref, Price: 60, Stack: 40, Contents: []commerce.Content{{Ref: ref, Stack: 40}}}}
	c.MissionInventory = c.MissionInventory[:1]
	c.ActiveCOS.Container.Rows = nil
	ledger := &junkEarnings{}
	rules, _ := junkmarket.ParseRules("")
	rt.JunkMarket = &JunkMarketDesk{Store: ledger, Rules: rules}
	rt.NpcRoster[0].Codename = "NPC_KT_SPECIAL"
	before := goldOf(c)
	trade(t, rt, c, wire.ItemMoveRequest{MovementType: wire.MoveTypeCosShopBuy, NpcGID: 17, ShopSlot: 2, Quantity: 3, CosGID: c.ActiveCOS.GID})
	if goldOf(c) >= before || ledger.gold != 0 {
		t.Fatalf("cargo for %d gold earned %d", before-goldOf(c), ledger.gold)
	}
}

/*
================
junkEarnings

A market store that only counts what the towns earn.
================
*/
type junkEarnings struct {
	JunkMarketStore
	gold int64
}

/*
================
junkEarnings.JunkEarn
================
*/
func (e *junkEarnings) JunkEarn(_, _ string, gold int64) error {
	e.gold += gold
	return nil
}
