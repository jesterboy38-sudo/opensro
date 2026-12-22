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
	junkTestArrow = "ITEM_ETC_AMMO_ARROW_01"
	junkTestStone = "ITEM_ETC_ARCHEMY_MAGICSTONE_STR_01"
	junkTestLuck  = "ITEM_ETC_ARCHEMY_MAGICSTONE_LUCK_01"
	junkTestGold  = int64(50_000_000)
	// The shop prices of an arrow and of a stone.
	junkTestArrowPrice = 2
	junkTestStonePrice = 500
)

/*
================
junkMarketFixture

A character beside Gori, who also sells shares for gold, with two stacks of arrows, a stone, a Luck stone and
a bound stack of arrows, in a shard whose market has just opened.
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
	arrow := add(6201, junkTestArrow, [4]int64{3, 3, 4, 1}, junkTestArrowPrice)
	stone := add(6202, junkTestStone, [4]int64{3, 3, 11, 1}, junkTestStonePrice)
	luck := add(6203, junkTestLuck, [4]int64{3, 3, 11, 1}, junkTestStonePrice)
	row := func(slot int64, ref *enterworld.ItemRef, count int64) enterworld.InventoryRow {
		return enterworld.InventoryRow{Slot: slot, RefObjID: ref.RefObjID, Codename: ref.Codename, TypeFlags: ref.TypeFlags(),
			StackCount: count, VarianceBits: "0"}
	}
	bound := row(26, arrow, 100)
	bound.CharacterBound = true
	seed, gold := testCharacter(), junkTestGold
	seed.Gold = &gold
	// Slot 7 is the worn quiver: arrows there are not in the bag.
	seed.MissionInventory = []enterworld.InventoryRow{row(7, arrow, 250), row(21, arrow, 250), row(22, arrow, 50),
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
		request.Stock = junkmarket.StockArrows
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
	quoted.Quote.Version++
	if *settled.Trade != *quoted.Quote {
		t.Fatalf("%s settled %+v, quoted %+v", kind, *settled.Trade, *quoted.Quote)
	}
	return settled, frames
}

/*
================
TestJunkMarketTradesAsQuoted

Deposit, buy and cash out: each settles at its quote, the bag and the gold
follow, and only the arrows that are free to sell leave the bag.
================
*/
func TestJunkMarketTradesAsQuoted(t *testing.T) {
	t.Parallel()
	rt, c, _ := junkMarketFixture(t)
	view, _ := junkAsk(t, rt, c, junkRequest{Op: junkOpView})
	arrows := view.View.Stocks[0]
	if arrows.Items != 300 || arrows.Value != 300*junkTestArrowPrice || arrows.Price != domain.JunkPriceScale || arrows.Pot != 0 {
		t.Fatalf("arrows before any trade: %+v", arrows)
	}
	if stones := view.View.Stocks[2]; stones.Items != 3 || stones.Value != 3*junkTestStonePrice {
		t.Fatalf("a Luck stone counted as junk: %+v", stones)
	}

	rows := len(c.MissionInventory)
	settled, frames := junkSettle(t, rt, c, domain.JunkDeposit, 0)
	if len(c.MissionInventory) != rows-2 || goldOfT(t, c) != junkTestGold {
		t.Fatalf("the deposit left %d rows, %d gold", len(c.MissionInventory), goldOfT(t, c))
	}
	for i, slot := range []byte{21, 22} {
		if want := wire.EncodeGroundDropResult(slot); string(frames[i].Payload) != string(want) {
			t.Fatalf("frame %d is %x, want slot %d emptied", i, frames[i].Payload, slot)
		}
	}
	if held := settled.View.Stocks[0]; held.Items != 0 || held.Shares == 0 || held.Cost != 300*junkTestArrowPrice {
		t.Fatalf("after the deposit: %+v", held)
	}

	settled, _ = junkSettle(t, rt, c, domain.JunkBuy, 10_000_000)
	held := settled.View.Stocks[0]
	if held.Price <= arrows.Price || goldOfT(t, c) != junkTestGold-settled.Trade.Gold || held.Worth >= held.Cost {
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
		{"no bolts", junkRefusedNothing, junkRequest{Op: junkOpQuote, Kind: domain.JunkDeposit, Stock: junkmarket.StockBolts}},
		{"unquoted buy", junkRefusedMoved, junkRequest{Op: junkOpTrade, Kind: domain.JunkBuy, Amount: 100}},
		{"unquoted shares", junkRefusedShares, junkRequest{Op: junkOpTrade, Kind: domain.JunkSell, Amount: 5, Version: 1}},
		{"claimed value", junkRefusedMoved, junkRequest{Op: junkOpTrade, Kind: domain.JunkDeposit, Version: 1, Expect: 9_000_000}},
		{"below zero", junkRefusedRequest, junkRequest{Op: junkOpTrade, Kind: domain.JunkBuy, Amount: -5, Version: 1}},
		{"unknown kind", junkRefusedRequest, junkRequest{Op: junkOpTrade, Kind: "short", Amount: 5, Version: 1}},
		{"unknown stock", junkRefusedRequest, junkRequest{Op: junkOpView, Stock: "silk"}},
	} {
		if answer, _ := junkAsk(t, rt, c, test.junkRequest); answer.OK || answer.Error != test.want {
			t.Errorf("%s: %+v, want %s", test.name, answer, test.want)
		}
	}
	for _, payload := range []string{"", "{}", `{"op":"view","stock":"arrows","range":"day","price":1}`, `{"op":"view","stock":"arrows","range":"day"} 1`} {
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
