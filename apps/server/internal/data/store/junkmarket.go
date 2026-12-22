/*
===========================================================================

junkmarket.go - the junk market's tables and its one trade door

Port-only, custom (SRO_JUNK_MARKET, game/junkmarket); off, nothing calls
these doors. The market's gold lives in junk_stocks.pot and nowhere else. A
trade is one store transaction over the character (its gold, and its bag for
a deposit), the stock, the account's holding, the price bar and the trade
row, so gold, junk and shares move together or not at all:

	buy      character's gold -> the stock; shares -> the account
	deposit  bag junk is destroyed, its shop price -> the stock; shares ->
	         the account
	sell     the account's shares are destroyed; the stock's gold -> the
	         character, less the fee, which leaves the game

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
CREATE TABLE IF NOT EXISTS junk_stocks (
  division TEXT    NOT NULL,
  stock    TEXT    NOT NULL,
  start    INTEGER NOT NULL CHECK (start > 0),
  depth    INTEGER NOT NULL CHECK (depth > 0),
  supply   INTEGER NOT NULL CHECK (supply >= 0),
  pot      INTEGER NOT NULL CHECK (pot >= 0),
  version  INTEGER NOT NULL,
  PRIMARY KEY (division, stock)
);
CREATE TABLE IF NOT EXISTS junk_holdings (
  division TEXT    NOT NULL,
  account  TEXT    NOT NULL,
  stock    TEXT    NOT NULL,
  shares   INTEGER NOT NULL CHECK (shares > 0),
  cost     INTEGER NOT NULL CHECK (cost >= 0),
  PRIMARY KEY (division, account, stock)
);
CREATE TABLE IF NOT EXISTS junk_bars (
  division TEXT    NOT NULL,
  stock    TEXT    NOT NULL,
  at_ms    INTEGER NOT NULL,
  price    INTEGER NOT NULL,
  volume   INTEGER NOT NULL,
  PRIMARY KEY (division, stock, at_ms)
);
CREATE TABLE IF NOT EXISTS junk_trades (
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
		if _, err := tx.Exec(`INSERT INTO junk_stocks (division, stock, start, depth, supply, pot, version)
VALUES (?, ?, ?, ?, 0, 0, 1) ON CONFLICT (division, stock) DO UPDATE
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
	rows, err := s.syncDBLocked().Query(`SELECT stock, start, depth, supply, pot, version FROM junk_stocks
WHERE division = ?`, division)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stocks := map[string]domain.JunkStock{}
	for rows.Next() {
		stock := domain.JunkStock{Division: division}
		if err := rows.Scan(&stock.Key, &stock.Start, &stock.Depth, &stock.Supply, &stock.Pot, &stock.Version); err != nil {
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
	rows, err := s.syncDBLocked().Query("SELECT stock, shares, cost FROM junk_holdings WHERE division = ? AND account = ?",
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
	rows, err := s.syncDBLocked().Query(`SELECT at_ms, price, volume FROM junk_bars
WHERE division = ?1 AND stock = ?2 AND at_ms >= COALESCE(
  (SELECT MAX(at_ms) FROM junk_bars WHERE division = ?1 AND stock = ?2 AND at_ms < ?3), ?3)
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
JunkTrade

Settles one trade whole, or refuses and changes nothing.
================
*/
func (s *Store) JunkTrade(req domain.JunkTradeRequest) (domain.JunkTrade, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil || req.Character == nil || req.Character.AccountID == "" || req.BarMs < 1 {
		return domain.JunkTrade{}, domain.ErrJunkUnavailable
	}
	c := req.Character
	division, owned := s.ownCharacterLocked(c, c.AccountID)
	if !owned {
		return domain.JunkTrade{}, domain.ErrJunkUnavailable
	}
	// Both reads come before the transaction: the store has one connection.
	stock, holding, err := s.junkStateLocked(division, c.AccountID, req.Stock)
	if err != nil {
		return domain.JunkTrade{}, err
	}
	if stock.Version != req.Version {
		return domain.JunkTrade{}, domain.ErrJunkMoved
	}
	committed := *c
	next, trade, err := settleJunk(req, stock, &holding, &committed)
	if err != nil {
		return domain.JunkTrade{}, err
	}
	trade.AtMs = s.now().UnixMilli()

	door := junkDoors[req.Kind]
	tx, err := s.beginCharacterTxLocked(door)
	if err != nil {
		return domain.JunkTrade{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.upsertCharacter(division, &committed); err != nil {
		return domain.JunkTrade{}, err
	}
	if err := writeJunkTradeTx(tx.Tx, c, next, holding, trade, req.BarMs); err != nil {
		return domain.JunkTrade{}, err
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
	err := db.QueryRow("SELECT start, depth, supply, pot, version FROM junk_stocks WHERE division = ? AND stock = ?",
		division, key).Scan(&stock.Start, &stock.Depth, &stock.Supply, &stock.Pot, &stock.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return stock, holding, domain.ErrJunkUnavailable
	}
	if err != nil {
		return stock, holding, err
	}
	err = db.QueryRow("SELECT shares, cost FROM junk_holdings WHERE division = ? AND account = ? AND stock = ?",
		division, account, key).Scan(&holding.Shares, &holding.Cost)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return stock, holding, err
	}
	return stock, holding, nil
}

/*
================
settleJunk

What the trade makes of the stock, the holding and the character's copy. A
sale takes its part of what the holding cost with it, so the profit the
window shows is always about the shares still held.
================
*/
func settleJunk(req domain.JunkTradeRequest, stock domain.JunkStock, holding *domain.JunkHolding, c *domain.Character) (domain.JunkStock, domain.JunkTrade, error) {
	gold := ledgerGold(c)
	switch req.Kind {
	case domain.JunkBuy:
		if req.Gold > gold {
			return stock, domain.JunkTrade{}, domain.ErrJunkFunds
		}
		next, trade, err := stock.Buy(req.Gold)
		if err != nil {
			return stock, trade, err
		}
		gold -= trade.Gold
		c.Gold = &gold
		holding.Shares, holding.Cost = holding.Shares+trade.Shares, holding.Cost+trade.Gold
		return next, trade, nil
	case domain.JunkDeposit:
		kept, slots, items, value := takeJunk(c.MissionInventory, req.Value)
		if len(slots) == 0 {
			return stock, domain.JunkTrade{}, domain.ErrJunkNothing
		}
		if value != req.Expect {
			return stock, domain.JunkTrade{}, domain.ErrJunkMoved
		}
		next, trade, err := stock.Deposit(value, items)
		if err != nil {
			return stock, trade, err
		}
		c.MissionInventory, trade.Slots = kept, slots
		holding.Shares, holding.Cost = holding.Shares+trade.Shares, holding.Cost+trade.Gold
		return next, trade, nil
	case domain.JunkSell:
		if req.Shares > holding.Shares {
			return stock, domain.JunkTrade{}, domain.ErrJunkShares
		}
		next, trade, err := stock.Sell(req.Shares, req.FeePercent)
		if err != nil {
			return stock, trade, err
		}
		if gold > math.MaxInt64-trade.Gold {
			return stock, domain.JunkTrade{}, fmt.Errorf("junk market: character %d gold would overflow", c.ID)
		}
		gold += trade.Gold - trade.Fee
		c.Gold = &gold
		// A float keeps the product of two large counts in range; the part
		// is display only, and selling everything takes it all.
		part := int64(float64(holding.Cost) * (float64(trade.Shares) / float64(holding.Shares)))
		holding.Shares -= trade.Shares
		holding.Cost = max(holding.Cost-part, 0)
		return next, trade, nil
	}
	return stock, domain.JunkTrade{}, domain.ErrJunkUnavailable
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
writeJunkTradeTx
================
*/
func writeJunkTradeTx(tx *sql.Tx, c *domain.Character, stock domain.JunkStock, holding domain.JunkHolding, trade domain.JunkTrade, barMs int64) error {
	if _, err := tx.Exec("UPDATE junk_stocks SET supply = ?, pot = ?, version = ? WHERE division = ? AND stock = ?",
		stock.Supply, stock.Pot, stock.Version, stock.Division, stock.Key); err != nil {
		return err
	}
	var err error
	if holding.Shares == 0 {
		_, err = tx.Exec("DELETE FROM junk_holdings WHERE division = ? AND account = ? AND stock = ?",
			stock.Division, c.AccountID, stock.Key)
	} else {
		_, err = tx.Exec(`INSERT INTO junk_holdings (division, account, stock, shares, cost) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (division, account, stock) DO UPDATE SET shares = excluded.shares, cost = excluded.cost`,
			stock.Division, c.AccountID, stock.Key, holding.Shares, holding.Cost)
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO junk_bars (division, stock, at_ms, price, volume) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (division, stock, at_ms) DO UPDATE SET price = excluded.price, volume = volume + excluded.volume`,
		stock.Division, stock.Key, trade.AtMs-trade.AtMs%barMs, trade.Price, trade.Gold); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO junk_trades (at_ms, division, account, char_id, stock, kind, gold, fee, shares, items, price)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, trade.AtMs, stock.Division, c.AccountID, c.ID, stock.Key, trade.Kind, trade.Gold,
		trade.Fee, trade.Shares, trade.Items, trade.Price)
	return err
}
