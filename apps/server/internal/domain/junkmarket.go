/*
===========================================================================

junkmarket.go - the junk market's stocks, its price curve and its requests

Port-only, custom (SRO_JUNK_MARKET, game/junkmarket): the original game has
no such market. Players buy shares of a junk stock with gold, or with junk
at its shop price, and cash them out of the gold the stock holds.

The price is a straight line over the shares in existence:

	price(S) = P + 3 P^2 S / (2 D)

P is the first share's price and D the gold that doubles it. A trade pays the
area under that line between the shares before it and after it, so the price
slides during the trade, and the gold a stock holds always equals the area
under its whole line. That is the rule that keeps the market solvent: every
share can be cashed out and no coin is ever made for one. A buyer's price
rounds up and a seller's down, so the odd coin stays in the stock.

===========================================================================
*/
package domain

import (
	"errors"
	"math"
	"math/big"
)

// JunkMaxPot is the most gold one stock holds. Every balance, fee and share
// count under it stays far inside int64 and a browser's exact integers.
const JunkMaxPot = 1_000_000_000_000_000

// JunkPriceScale is the parts of a gold coin a published price counts in.
const JunkPriceScale = 100

// The kinds of a trade.
const (
	JunkBuy     = "buy"
	JunkDeposit = "deposit"
	JunkSell    = "sell"
)

// The refusals of a trade. None of them changes anything.
var (
	ErrJunkUnavailable = errors.New("junk market: unavailable")
	ErrJunkAmount      = errors.New("junk market: the amount buys or sells nothing")
	ErrJunkFunds       = errors.New("junk market: not enough gold")
	ErrJunkShares      = errors.New("junk market: not enough shares")
	ErrJunkNothing     = errors.New("junk market: no junk of this stock in the bag")
	ErrJunkMoved       = errors.New("junk market: the stock changed since the quote")
	ErrJunkFull        = errors.New("junk market: the stock holds all the gold it can")
)

/*
================
JunkStock

One stock of a division. Start and Depth are the curve's P and D, kept on
the stock because the gold it holds answers to the curve it was paid under:
a changed setting only reaches a stock without shares. Version counts the
trades, so a quote names the exact price it was made at.
================
*/
type JunkStock struct {
	Division string
	Key      string
	Start    int64
	Depth    int64
	Supply   int64
	Pot      int64
	Version  int64
}

/*
================
JunkHolding

An account's shares of one stock and the gold they cost it.
================
*/
type JunkHolding struct {
	Stock  string
	Shares int64
	Cost   int64
}

/*
================
JunkBar

What one stretch of time did to a stock: its last price and the gold traded.
================
*/
type JunkBar struct {
	AtMs   int64
	Price  int64
	Volume int64
}

/*
================
JunkTradeRequest

One trade for the character whose lane asks. Gold is a buy's budget and
Shares a sale's count. A deposit values each bag row through Value (ok false
leaves the row alone) and must come to Expect, the value the player agreed
to. Version is the stock's at the quote.
================
*/
type JunkTradeRequest struct {
	Character  *Character
	Stock      string
	Kind       string
	Version    int64
	Gold       int64
	Shares     int64
	Expect     int64
	Value      func(InventoryRow) (gold int64, ok bool)
	FeePercent int64
	BarMs      int64
}

/*
================
JunkTrade

A trade as it settled or, from Quote, as it would. Gold is what crossed the
curve, before the fee; Items and Slots are a deposit's.
================
*/
type JunkTrade struct {
	Stock  string
	Kind   string
	Gold   int64
	Fee    int64
	Shares int64
	Items  int64
	Slots  []int64
	Price  int64
	AtMs   int64
}

/*
================
JunkStock.areaParts

The area under the curve below shares, in parts of 4 D: 4 D P S + 3 P^2 S^2.
Whole numbers, so nothing is lost before the one rounding of a trade.
================
*/
func (s JunkStock) areaParts(shares int64) *big.Int {
	count, start := big.NewInt(shares), big.NewInt(s.Start)
	flat := new(big.Int).Mul(s.parts(), start)
	flat.Mul(flat, count)
	slope := new(big.Int).Mul(start, count)
	slope.Mul(slope, slope)
	slope.Mul(slope, big.NewInt(3))
	return flat.Add(flat, slope)
}

/*
================
JunkStock.parts
================
*/
func (s JunkStock) parts() *big.Int {
	return new(big.Int).Mul(big.NewInt(4), big.NewInt(s.Depth))
}

/*
================
JunkStock.Cost

The gold that buys shares more, rounded up; ok false past JunkMaxPot.
================
*/
func (s JunkStock) Cost(shares int64) (gold int64, ok bool) {
	area := s.areaParts(s.Supply + shares)
	area.Sub(area, s.areaParts(s.Supply))
	parts := s.parts()
	area.Add(area, new(big.Int).Sub(parts, big.NewInt(1)))
	area.Quo(area, parts)
	if !area.IsInt64() || area.Int64() > JunkMaxPot-s.Pot {
		return 0, false
	}
	return area.Int64(), true
}

/*
================
JunkStock.Proceeds

The gold the last shares leave the stock for, rounded down.
================
*/
func (s JunkStock) Proceeds(shares int64) int64 {
	area := s.areaParts(s.Supply)
	area.Sub(area, s.areaParts(s.Supply-shares))
	return area.Quo(area, s.parts()).Int64()
}

/*
================
JunkStock.SharesFor

The most shares a budget buys. No share costs less than Start, which bounds
the search.
================
*/
func (s JunkStock) SharesFor(gold int64) int64 {
	low, high := int64(0), gold/s.Start
	for low < high {
		middle := low + (high-low+1)/2
		if cost, ok := s.Cost(middle); ok && cost <= gold {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return low
}

/*
================
JunkStock.Price

The next share's price in JunkPriceScale parts of a coin, rounded to the
nearest.
================
*/
func (s JunkStock) Price() int64 {
	start := big.NewInt(s.Start)
	twice := new(big.Int).Mul(big.NewInt(2), big.NewInt(s.Depth))
	price := new(big.Int).Mul(start, big.NewInt(s.Supply))
	price.Mul(price, big.NewInt(3))
	price.Add(price, twice)
	price.Mul(price, start)
	price.Mul(price, big.NewInt(JunkPriceScale))
	price.Add(price, big.NewInt(s.Depth))
	price.Quo(price, twice)
	if !price.IsInt64() {
		return math.MaxInt64
	}
	return price.Int64()
}

/*
================
JunkFee

The part of a cash-out that leaves the game, rounded up so that a sale cut
into small pieces never pays less.
================
*/
func JunkFee(gold, percent int64) int64 {
	return (gold*percent + 99) / 100
}

/*
================
JunkStock.Buy

The stock after a budget buys what it can, and the trade.
================
*/
func (s JunkStock) Buy(gold int64) (JunkStock, JunkTrade, error) {
	if gold < 1 {
		return s, JunkTrade{}, ErrJunkAmount
	}
	if gold > JunkMaxPot-s.Pot {
		return s, JunkTrade{}, ErrJunkFull
	}
	shares := s.SharesFor(gold)
	if shares < 1 {
		return s, JunkTrade{}, ErrJunkAmount
	}
	cost, _ := s.Cost(shares)
	next := s
	next.Supply, next.Pot, next.Version = s.Supply+shares, s.Pot+cost, s.Version+1
	return next, JunkTrade{Stock: s.Key, Kind: JunkBuy, Gold: cost, Shares: shares, Price: next.Price()}, nil
}

/*
================
JunkStock.Deposit

A buy paid with junk worth value. The whole value joins the stock: there is
no change to hand back for the part of a share it did not reach.
================
*/
func (s JunkStock) Deposit(value, items int64) (JunkStock, JunkTrade, error) {
	next, trade, err := s.Buy(value)
	if err != nil {
		return s, JunkTrade{}, err
	}
	next.Pot = s.Pot + value
	trade.Kind, trade.Gold, trade.Items = JunkDeposit, value, items
	return next, trade, nil
}

/*
================
JunkStock.Sell

The stock after shares are cashed out, and the trade with its fee. The fee
leaves the stock with the rest: it goes to nobody.
================
*/
func (s JunkStock) Sell(shares, feePercent int64) (JunkStock, JunkTrade, error) {
	if shares < 1 {
		return s, JunkTrade{}, ErrJunkAmount
	}
	if shares > s.Supply {
		return s, JunkTrade{}, ErrJunkShares
	}
	gold := s.Proceeds(shares)
	fee := JunkFee(gold, feePercent)
	if gold-fee < 1 {
		return s, JunkTrade{}, ErrJunkAmount
	}
	next := s
	next.Supply, next.Pot, next.Version = s.Supply-shares, s.Pot-gold, s.Version+1
	return next, JunkTrade{Stock: s.Key, Kind: JunkSell, Gold: gold, Fee: fee, Shares: shares, Price: next.Price()}, nil
}
