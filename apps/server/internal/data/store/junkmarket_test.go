/*
===========================================================================

junkmarket_test.go - the junk market's trade door: gold, junk and shares
move together or not at all, and a restart loses none of them

===========================================================================
*/
package store

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"opensro.online/server/internal/domain"
)

const (
	junkTestStock = "arrows"
	junkTestItem  = "ITEM_ETC_AMMO_ARROW_01"
	junkTestFee   = 5
	junkTestBarMs = int64(15 * 60 * 1000)
	junkTestDepth = 15_000_000
	junkTestGold  = int64(100_000_000)
	// junkTestPrice is what a test shop pays for one arrow.
	junkTestPrice = 3
)

/*
================
junkFixture

A store with an open stock and a rich character that carries two stacks of
arrows beside its own sword.
================
*/
func junkFixture(t *testing.T, dir string) (*Store, *testClock, *domain.Character) {
	t.Helper()
	clock := newTestClock()
	s := openTest(t, dir, clock)
	c := seededCharacter()
	gold := junkTestGold
	c.Gold = &gold
	for i, count := range []int64{250, 40} {
		c.MissionInventory = append(c.MissionInventory, domain.InventoryRow{Slot: 30 + int64(i), Codename: junkTestItem,
			RefObjID: 62, StackCount: count})
	}
	if err := s.CreateCharacter(testDivision, marketSeller, c); err != nil {
		t.Fatal(err)
	}
	openJunkStock(t, s, junkTestDepth)
	return s, clock, c
}

/*
================
openJunkStock
================
*/
func openJunkStock(t *testing.T, s *Store, depth int64) {
	t.Helper()
	if err := s.OpenJunkStocks([]domain.JunkStock{{Division: testDivision, Key: junkTestStock, Start: 1, Depth: depth}}); err != nil {
		t.Fatal(err)
	}
}

/*
================
junkStateOf
================
*/
func junkStateOf(t *testing.T, s *Store) (domain.JunkStock, domain.JunkHolding) {
	t.Helper()
	stocks, err := s.JunkStocks(testDivision)
	if err != nil {
		t.Fatal(err)
	}
	held, err := s.JunkHoldings(testDivision, marketSeller)
	if err != nil {
		t.Fatal(err)
	}
	return stocks[junkTestStock], held[junkTestStock]
}

/*
================
junkRequest
================
*/
func junkRequest(s domain.JunkStock, c *domain.Character, kind string) domain.JunkTradeRequest {
	return domain.JunkTradeRequest{Character: c, Stock: junkTestStock, Kind: kind, Version: s.Version, FeePercent: junkTestFee,
		BarMs: junkTestBarMs, Value: func(row domain.InventoryRow) (int64, bool) {
			return row.StackCount * junkTestPrice, row.Codename == junkTestItem
		}}
}

/*
================
junkSnapshot

Every row a trade may write and the live record, as one string.
================
*/
func junkSnapshot(t *testing.T, s *Store, c *domain.Character) string {
	t.Helper()
	stock, held := junkStateOf(t, s)
	bars, err := s.JunkBars(testDivision, junkTestStock, 0)
	if err != nil {
		t.Fatal(err)
	}
	var trades, ledger int
	if err := s.syncDBLocked().QueryRow("SELECT (SELECT COUNT(*) FROM junk_trades), (SELECT COUNT(*) FROM economy_ledger)").Scan(&trades, &ledger); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(stock, held, bars, trades, ledger, *c.Gold, c.MissionInventory)
}

/*
================
TestJunkTradeKeepsEveryCoin

A deposit, a buy and a full cash-out: at each step the character's gold, the
stock's and the fees add up to what there was, plus the junk's shop price.
================
*/
func TestJunkTradeKeepsEveryCoin(t *testing.T) {
	t.Parallel()
	s, clock, c := junkFixture(t, t.TempDir())
	rows := len(c.MissionInventory)
	stock, _ := junkStateOf(t, s)

	deposit := junkRequest(stock, c, domain.JunkDeposit)
	deposit.Expect = 290 * junkTestPrice
	trade, err := s.JunkTrade(deposit)
	if err != nil {
		t.Fatal(err)
	}
	if trade.Items != 290 || len(trade.Slots) != 2 || len(c.MissionInventory) != rows-2 || *c.Gold != junkTestGold {
		t.Fatalf("deposit %+v left %d rows and %d gold", trade, len(c.MissionInventory), *c.Gold)
	}
	stock, held := junkStateOf(t, s)
	if stock.Pot != deposit.Expect || held.Shares != trade.Shares || held.Cost != deposit.Expect {
		t.Fatalf("after the deposit: %+v %+v", stock, held)
	}

	clock.Advance(time.Hour)
	buy := junkRequest(stock, c, domain.JunkBuy)
	buy.Gold = 40_000_000
	if trade, err = s.JunkTrade(buy); err != nil {
		t.Fatal(err)
	}
	stock, held = junkStateOf(t, s)
	if *c.Gold != junkTestGold-trade.Gold || stock.Pot != deposit.Expect+trade.Gold || held.Shares != stock.Supply {
		t.Fatalf("after the buy: %+v %+v, %d gold", stock, held, *c.Gold)
	}

	sell := junkRequest(stock, c, domain.JunkSell)
	sell.Shares = held.Shares
	if trade, err = s.JunkTrade(sell); err != nil {
		t.Fatal(err)
	}
	stock, held = junkStateOf(t, s)
	if held != (domain.JunkHolding{}) || stock.Supply != 0 {
		t.Fatalf("after cashing all out: %+v %+v", stock, held)
	}
	if got, want := *c.Gold+stock.Pot+trade.Fee, junkTestGold+deposit.Expect; got != want || trade.Fee < 1 {
		t.Fatalf("%d gold accounted for, want %d (fee %d)", got, want, trade.Fee)
	}
	now := clock.Now().UnixMilli()
	bars, err := s.JunkBars(testDivision, junkTestStock, now-now%junkTestBarMs)
	if err != nil || len(bars) != 2 {
		t.Fatalf("the hour's bar and the one before it: %+v %v", bars, err)
	}
}

/*
================
TestJunkTradeFailedCommitChangesNothing
================
*/
func TestJunkTradeFailedCommitChangesNothing(t *testing.T) {
	t.Parallel()
	s := openTestSync(t, t.TempDir(), newTestClock())
	c := seededCharacter()
	gold := junkTestGold
	c.Gold = &gold
	c.MissionInventory = append(c.MissionInventory, domain.InventoryRow{Slot: 30, Codename: junkTestItem, RefObjID: 62, StackCount: 100})
	if err := s.CreateCharacter(testDivision, marketSeller, c); err != nil {
		t.Fatal(err)
	}
	openJunkStock(t, s, junkTestDepth)
	for _, kind := range []string{domain.JunkBuy, domain.JunkDeposit, domain.JunkSell} {
		stock, held := junkStateOf(t, s)
		request := junkRequest(stock, c, kind)
		request.Gold, request.Shares, request.Expect = 1_000_000, held.Shares, 100*junkTestPrice
		before := junkSnapshot(t, s, c)
		s.FailCommits(errors.New("disk failure"))
		if _, err := s.JunkTrade(request); err == nil {
			t.Fatalf("%s: a failed commit was accepted", kind)
		}
		s.FailCommits(nil)
		if after := junkSnapshot(t, s, c); after != before {
			t.Fatalf("%s: a failed commit changed\n%s\nto\n%s", kind, before, after)
		}
		if _, err := s.JunkTrade(request); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if after := junkSnapshot(t, s, c); after == before {
			t.Fatalf("%s: the real commit changed nothing", kind)
		}
	}
}

/*
================
TestJunkTradeRefusalsChangeNothing
================
*/
func TestJunkTradeRefusalsChangeNothing(t *testing.T) {
	t.Parallel()
	s, _, c := junkFixture(t, t.TempDir())
	stock, _ := junkStateOf(t, s)
	before := junkSnapshot(t, s, c)
	for name, tc := range map[string]struct {
		kind   string
		change func(*domain.JunkTradeRequest)
		want   error
	}{
		"more gold than carried":    {domain.JunkBuy, func(r *domain.JunkTradeRequest) { r.Gold = junkTestGold + 1 }, domain.ErrJunkFunds},
		"no gold":                   {domain.JunkBuy, func(r *domain.JunkTradeRequest) {}, domain.ErrJunkAmount},
		"negative gold":             {domain.JunkBuy, func(r *domain.JunkTradeRequest) { r.Gold = -100 }, domain.ErrJunkAmount},
		"an old quote":              {domain.JunkBuy, func(r *domain.JunkTradeRequest) { r.Gold, r.Version = 100, r.Version-1 }, domain.ErrJunkMoved},
		"shares never bought":       {domain.JunkSell, func(r *domain.JunkTradeRequest) { r.Shares = 1 }, domain.ErrJunkShares},
		"negative shares":           {domain.JunkSell, func(r *domain.JunkTradeRequest) { r.Shares = -1 }, domain.ErrJunkAmount},
		"a bag changed since":       {domain.JunkDeposit, func(r *domain.JunkTradeRequest) { r.Expect = 1 }, domain.ErrJunkMoved},
		"a bag without junk":        {domain.JunkDeposit, func(r *domain.JunkTradeRequest) { r.Value = nil }, domain.ErrJunkNothing},
		"a stock that is not there": {domain.JunkBuy, func(r *domain.JunkTradeRequest) { r.Gold, r.Stock = 100, "gems" }, domain.ErrJunkUnavailable},
		"an unknown kind":           {"short", func(r *domain.JunkTradeRequest) {}, domain.ErrJunkUnavailable},
	} {
		request := junkRequest(stock, c, tc.kind)
		tc.change(&request)
		if _, err := s.JunkTrade(request); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if after := junkSnapshot(t, s, c); after != before {
		t.Fatalf("a refusal changed\n%s\nto\n%s", before, after)
	}
}

/*
================
TestJunkMarketSurvivesARestart

Shares and gold come back as they were, and a changed curve setting waits
until nobody owns a share.
================
*/
func TestJunkMarketSurvivesARestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, clock, c := junkFixture(t, dir)
	stock, _ := junkStateOf(t, s)
	buy := junkRequest(stock, c, domain.JunkBuy)
	buy.Gold = 5_000_000
	if _, err := s.JunkTrade(buy); err != nil {
		t.Fatal(err)
	}
	stock, held := junkStateOf(t, s)
	gold := *c.Gold
	s.Close()

	s = openTest(t, dir, clock)
	openJunkStock(t, s, 2*junkTestDepth)
	if again, heldAgain := junkStateOf(t, s); again != stock || heldAgain != held {
		t.Fatalf("restart: %+v %+v, want %+v %+v", again, heldAgain, stock, held)
	}
	c = s.characterByIDLocked(testDivision, c.ID)
	if c == nil || *c.Gold != gold {
		t.Fatalf("the character came back as %+v", c)
	}
	sell := junkRequest(stock, c, domain.JunkSell)
	sell.Shares = held.Shares
	if _, err := s.JunkTrade(sell); err != nil {
		t.Fatal(err)
	}
	openJunkStock(t, s, 2*junkTestDepth)
	if empty, _ := junkStateOf(t, s); empty.Depth != 2*junkTestDepth {
		t.Fatalf("an empty stock kept the old curve: %+v", empty)
	}
}
