/*
===========================================================================

junkmarket.go - the junk market's tables and its one trade door

Port-only, custom (SRO_JUNK_MARKET, game/junkmarket); off, nothing calls
these doors. The market's gold lives in town_stocks.pot and, earned but
not paid to the shares yet, town_stocks.reserve. A trade is one store
transaction over the character (its gold, and its bag for a deposit), each
stock it touches, the account's holdings, the price bars and the trade rows,
so gold, junk and shares move together or not at all:

	buy      character's gold -> the stock; shares -> the account
	deposit  bag junk is destroyed, its shop price -> the stock; shares ->
	         the account
	sell     the account's shares are destroyed; the stock's gold -> the
	         character, less the fee, which leaves the game

Two more doors move a town's earnings: JunkEarn puts a part of what a shop
was just paid into the reserve, and JunkPay moves a minute's worth of it to
the pot.

The caller is the character's action lane under its division lock, as with a
bag listing (market.go), so the live record assigned after the commit is the
one that lane owns. The tables are additive and carry no schema stamp.

===========================================================================
*/
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"math"

	"opensro.online/server/internal/domain"
)

const junkMarketSchema = `
CREATE TABLE IF NOT EXISTS town_stocks (
  division TEXT    NOT NULL,
  stock    TEXT    NOT NULL,
  start    INTEGER NOT NULL CHECK (start > 0),
  depth    INTEGER NOT NULL CHECK (depth > 0),
  supply   INTEGER NOT NULL CHECK (supply >= 0),
  pot      INTEGER NOT NULL CHECK (pot >= 0),
  reserve  INTEGER NOT NULL CHECK (reserve >= 0),
  paid_ms  INTEGER NOT NULL,
  version  INTEGER NOT NULL,
  PRIMARY KEY (division, stock)
);
CREATE TABLE IF NOT EXISTS town_holdings (
  division TEXT    NOT NULL,
  account  TEXT    NOT NULL,
  stock    TEXT    NOT NULL,
  shares   INTEGER NOT NULL CHECK (shares > 0),
  cost     INTEGER NOT NULL CHECK (cost >= 0),
  PRIMARY KEY (division, account, stock)
);
CREATE TABLE IF NOT EXISTS town_bars (
  division TEXT    NOT NULL,
  stock    TEXT    NOT NULL,
  at_ms    INTEGER NOT NULL,
  price    INTEGER NOT NULL,
  volume   INTEGER NOT NULL,
  PRIMARY KEY (division, stock, at_ms)
);
CREATE TABLE IF NOT EXISTS town_trades (
  id       INTEGER PRIMARY KEY,
  at_ms    INTEGER NOT NULL,
  division TEXT    NOT NULL,
  account  TEXT    NOT NULL,
  char_id  INTEGER NOT NULL,
  stock    TEXT    NOT NULL,
  kind     TEXT    NOT NULL CHECK (kind IN ('buy', 'deposit', 'sell')),
  gold     INTEGER NOT NULL,
  fee      INTEGER NOT NULL,
  shares   INTEGER NOT NULL,
  items    INTEGER NOT NULL,
  price    INTEGER NOT NULL
);
`

// junkDoors names each kind's door for the economy and item ledgers
// (domain/economy.go).
var junkDoors = map[string]string{
	domain.JunkBuy:     "junk-market-buy",
	domain.JunkDeposit: "junk-market-deposit",
	domain.JunkSell:    "junk-market-sell",
}

/*
================
ensureJunkMarket
================
*/
func ensureJunkMarket(db *sql.DB) error {
	if _, err := db.Exec(junkMarketSchema); err != nil {
		return fmt.Errorf("junk market: %w", err)
	}
	return nil
}

/*
================
OpenJunkStocks

Creates the stocks a division lacks and hands the settings' curve to those
nobody owns a share of. A stock with shares keeps the curve they were bought
on: another one would owe them more or less gold than it holds.
================
*/
func (s *Store) OpenJunkStocks(stocks []domain.JunkStock) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return domain.ErrJunkUnavailable
	}
	tx, err := s.beginTxLocked()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, stock := range stocks {
		if _, err := tx.Exec(`INSERT INTO town_stocks (division, stock, start, depth, supply, pot, reserve, paid_ms, version)
VALUES (?, ?, ?, ?, 0, 0, 0, 0, 1) ON CONFLICT (division, stock) DO UPDATE
SET start = excluded.start, depth = excluded.depth, version = version + 1
WHERE supply = 0 AND (start <> excluded.start OR depth <> excluded.depth)`,
			stock.Division, stock.Key, stock.Start, stock.Depth); err != nil {
			return err
		}
	}
	return s.commitMarketTxLocked(tx, "junk-market-open")
}

/*
================
JunkStocks
================
*/
func (s *Store) JunkStocks(division string) (map[string]domain.JunkStock, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.db == nil {
		return nil, domain.ErrJunkUnavailable
	}
	rows, err := s.syncDBLocked().Query(`SELECT stock, start, depth, supply, pot, reserve, paid_ms, version FROM town_stocks
WHERE division = ?`, division)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stocks := map[string]domain.JunkStock{}
	for rows.Next() {
		stock := domain.JunkStock{Division: division}
		if err := rows.Scan(&stock.Key, &stock.Start, &stock.Depth, &stock.Supply, &stock.Pot,
			&stock.Reserve, &stock.PaidMs, &stock.Version); err != nil {
			return nil, err
		}
		stocks[stock.Key] = stock
	}
	return stocks, rows.Err()
}

/*
================
JunkHoldings
================
*/
func (s *Store) JunkHoldings(division, account string) (map[string]domain.JunkHolding, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.db == nil {
		return nil, domain.ErrJunkUnavailable
	}
	rows, err := s.syncDBLocked().Query("SELECT stock, shares, cost FROM town_holdings WHERE division = ? AND account = ?",
		division, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	held := map[string]domain.JunkHolding{}
	for rows.Next() {
		var holding domain.JunkHolding
		if err := rows.Scan(&holding.Stock, &holding.Shares, &holding.Cost); err != nil {
			return nil, err
		}
		held[holding.Stock] = holding
	}
	return held, rows.Err()
}

/*
================
JunkBars

A stock's bars from fromMs on, oldest first, led by the last one before it:
the price the first of them started from.
================
*/
func (s *Store) JunkBars(division, stock string, fromMs int64) ([]domain.JunkBar, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.db == nil {
		return nil, domain.ErrJunkUnavailable
	}
	rows, err := s.syncDBLocked().Query(`SELECT at_ms, price, volume FROM town_bars
WHERE division = ?1 AND stock = ?2 AND at_ms >= COALESCE(
  (SELECT MAX(at_ms) FROM town_bars WHERE division = ?1 AND stock = ?2 AND at_ms < ?3), ?3)
ORDER BY at_ms`, division, stock, fromMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bars []domain.JunkBar
	for rows.Next() {
		var bar domain.JunkBar
		if err := rows.Scan(&bar.AtMs, &bar.Price, &bar.Volume); err != nil {
			return nil, err
		}
		bars = append(bars, bar)
	}
	return bars, rows.Err()
}

//============================================================================

/*
================
JunkEarn

Adds what a town earned to its stock's reserve. The gold was paid to a shop
and has left its buyer already; a crash between the two loses the town its
part and makes no coin.
================
*/
func (s *Store) JunkEarn(division, stock string, gold int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil || gold < 1 {
		return domain.ErrJunkUnavailable
	}
	tx, err := s.beginTxLocked()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("UPDATE town_stocks SET reserve = MIN(reserve + ?1, ?2) WHERE division = ?3 AND stock = ?4",
		min(gold, domain.JunkMaxPot), domain.JunkMaxPot, division, stock); err != nil {
		return err
	}
	return s.commitMarketTxLocked(tx, "junk-market-earn")
}

/*
================
JunkPay

Pays every stock's shares their town's earnings up to now and marks the new
price. A stock too small for a whole coin yet keeps its clock, so its time
adds up.
================
*/
func (s *Store) JunkPay(division string, growthPercent, barMs int64) error {
	stocks, err := s.JunkStocks(division)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil || barMs < 1 {
		return domain.ErrJunkUnavailable
	}
	nowMs := s.now().UnixMilli()
	var paid []domain.JunkStock
	for key := range stocks {
		// Read again: a trade may have settled since the list was.
		stock, _, err := s.junkStateLocked(division, "", key)
		if err != nil {
			return err
		}
		if next := stock.Paid(nowMs, growthPercent); next.Pot != stock.Pot {
			paid = append(paid, next)
		}
	}
	if len(paid) == 0 {
		return nil
	}
	tx, err := s.beginTxLocked()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, stock := range paid {
		if err := writeJunkStockTx(tx, stock, 0, nowMs, barMs); err != nil {
			return err
		}
	}
	return s.commitMarketTxLocked(tx, "junk-market-pay")
}

/*
================
JunkTrade

Settles one trade whole, or refuses and changes nothing.
================
*/
func (s *Store) JunkTrade(req domain.JunkTradeRequest) (domain.JunkTrade, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	door, known := junkDoors[req.Kind]
	if s.db == nil || req.Character == nil || req.Character.AccountID == "" || req.BarMs < 1 || !known || len(req.Stocks) == 0 {
		return domain.JunkTrade{}, domain.ErrJunkUnavailable
	}
	c := req.Character
	division, owned := s.ownCharacterLocked(c, c.AccountID)
	if !owned {
		return domain.JunkTrade{}, domain.ErrJunkUnavailable
	}
	// The reads come before the transaction: the store has one connection.
	legs := make([]domain.JunkLeg, len(req.Stocks))
	var version int64
	for i, key := range req.Stocks {
		stock, holding, err := s.junkStateLocked(division, c.AccountID, key)
		if err != nil {
			return domain.JunkTrade{}, err
		}
		legs[i], version = domain.JunkLeg{Stock: stock, Holding: holding}, version+stock.Version
	}
	if version != req.Version {
		return domain.JunkTrade{}, domain.ErrJunkMoved
	}
	committed := *c
	trade, err := settleJunk(req, legs, &committed, s.now().UnixMilli())
	if err != nil {
		return domain.JunkTrade{}, err
	}

	tx, err := s.beginCharacterTxLocked(door)
	if err != nil {
		return domain.JunkTrade{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.upsertCharacter(division, &committed); err != nil {
		return domain.JunkTrade{}, err
	}
	for _, leg := range legs {
		if err := writeJunkLegTx(tx.Tx, c, leg, trade.AtMs, req.BarMs); err != nil {
			return domain.JunkTrade{}, err
		}
	}
	if err := s.commitMarketTxLocked(tx, door); err != nil {
		return domain.JunkTrade{}, err
	}
	c.Gold, c.MissionInventory = committed.Gold, committed.MissionInventory
	return trade, nil
}

/*
================
junkStateLocked
================
*/
func (s *Store) junkStateLocked(division, account, key string) (domain.JunkStock, domain.JunkHolding, error) {
	db := s.syncDBLocked()
	stock, holding := domain.JunkStock{Division: division, Key: key}, domain.JunkHolding{Stock: key}
	err := db.QueryRow("SELECT start, depth, supply, pot, reserve, paid_ms, version FROM town_stocks WHERE division = ? AND stock = ?",
		division, key).Scan(&stock.Start, &stock.Depth, &stock.Supply, &stock.Pot, &stock.Reserve, &stock.PaidMs, &stock.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return stock, holding, domain.ErrJunkUnavailable
	}
	if err != nil {
		return stock, holding, err
	}
	err = db.QueryRow("SELECT shares, cost FROM town_holdings WHERE division = ? AND account = ? AND stock = ?",
		division, account, key).Scan(&holding.Shares, &holding.Cost)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return stock, holding, err
	}
	return stock, holding, nil
}

/*
================
settleJunk

Carries the order through its stocks and pays it from, or to, the
character's copy.
================
*/
func settleJunk(req domain.JunkTradeRequest, legs []domain.JunkLeg, c *domain.Character, nowMs int64) (domain.JunkTrade, error) {
	order := domain.JunkOrder{Stock: req.Stock, Kind: req.Kind, Gold: req.Gold, Shares: req.Shares,
		FeePercent: req.FeePercent, GrowthPercent: req.GrowthPercent, NowMs: nowMs}
	gold := ledgerGold(c)
	if req.Kind == domain.JunkBuy && req.Gold > gold {
		return domain.JunkTrade{}, domain.ErrJunkFunds
	}
	kept, slots := c.MissionInventory, []int64(nil)
	if req.Kind == domain.JunkDeposit {
		kept, slots, order.Items, order.Gold = takeJunk(c.MissionInventory, req.Value)
		if len(slots) == 0 {
			return domain.JunkTrade{}, domain.ErrJunkNothing
		}
		if order.Gold != req.Expect {
			return domain.JunkTrade{}, domain.ErrJunkMoved
		}
	}
	trade, err := order.Settle(legs)
	if err != nil {
		return trade, err
	}
	switch req.Kind {
	case domain.JunkBuy:
		gold -= trade.Gold
	case domain.JunkSell:
		if gold > math.MaxInt64-trade.Gold {
			return trade, fmt.Errorf("junk market: character %d gold would overflow", c.ID)
		}
		gold += trade.Gold - trade.Fee
	}
	c.Gold, c.MissionInventory, trade.Slots = &gold, kept, slots
	return trade, nil
}

/*
================
takeJunk

The rows a deposit leaves in the bag, and the slots, count and value of the
ones it takes.
================
*/
func takeJunk(rows []domain.InventoryRow, judge func(domain.InventoryRow) (int64, bool)) (kept []domain.InventoryRow, slots []int64, items, value int64) {
	if judge == nil {
		return rows, nil, 0, 0
	}
	kept = make([]domain.InventoryRow, 0, len(rows))
	for _, row := range rows {
		gold, junk := judge(row)
		if !junk {
			kept = append(kept, row)
			continue
		}
		slots, items, value = append(slots, row.Slot), items+max(row.StackCount, 1), value+gold
	}
	return kept, slots, items, value
}

/*
================
writeJunkStockTx

A stock as a trade or a payment left it, and the bar its price falls in.
================
*/
func writeJunkStockTx(tx *sql.Tx, stock domain.JunkStock, volume, atMs, barMs int64) error {
	if _, err := tx.Exec(`UPDATE town_stocks SET supply = ?, pot = ?, reserve = ?, paid_ms = ?, version = ?
WHERE division = ? AND stock = ?`, stock.Supply, stock.Pot, stock.Reserve, stock.PaidMs, stock.Version,
		stock.Division, stock.Key); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO town_bars (division, stock, at_ms, price, volume) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (division, stock, at_ms) DO UPDATE SET price = excluded.price, volume = volume + excluded.volume`,
		stock.Division, stock.Key, atMs-atMs%barMs, stock.Price(), volume)
	return err
}

/*
================
writeJunkLegTx

One stock's part of a trade. A stock the order passed over writes nothing.
================
*/
func writeJunkLegTx(tx *sql.Tx, c *domain.Character, leg domain.JunkLeg, atMs, barMs int64) error {
	stock, holding, trade := leg.Stock, leg.Holding, leg.Trade
	if trade.Shares == 0 {
		return nil
	}
	if err := writeJunkStockTx(tx, stock, trade.Gold, atMs, barMs); err != nil {
		return err
	}
	var err error
	if holding.Shares == 0 {
		_, err = tx.Exec("DELETE FROM town_holdings WHERE division = ? AND account = ? AND stock = ?",
			stock.Division, c.AccountID, stock.Key)
	} else {
		_, err = tx.Exec(`INSERT INTO town_holdings (division, account, stock, shares, cost) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (division, account, stock) DO UPDATE SET shares = excluded.shares, cost = excluded.cost`,
			stock.Division, c.AccountID, stock.Key, holding.Shares, holding.Cost)
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO town_trades (at_ms, division, account, char_id, stock, kind, gold, fee, shares, items, price)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, atMs, stock.Division, c.AccountID, c.ID, stock.Key, trade.Kind, trade.Gold,
		trade.Fee, trade.Shares, trade.Items, trade.Price)
	return err
}
