/*
===========================================================================

junkmarket.go - the junk market's town stocks, their price and their trades

Port-only, custom (SRO_JUNK_MARKET, game/junkmarket): the original game has
no such market. Players buy shares of a town with junk at its shop price, or
with gold, and cash them out of the gold the town's stock holds.

The shape of the price is a straight line over the shares in existence:

	line(S) = P + 3 P^2 S / (2 D)

P is the first share's price and D the gold that doubles it. A(S) is the area
under that line up to S. The stock's gold, its pot, is spread over the line:

	price(S) = pot * line(S) / A(S)

and the last n shares are worth pot * (A(S) - A(S-n)) / A(S). So the price
moves in two ways. A trade slides it along the line. Gold that joins the pot
without a share, a town's earnings, lifts every share alike; gold that leaves
the pot would lower every share alike, which is how a later rule can move gold
from one town's stock to another's and make none.

All the shares together are always worth the pot and never more: every one can
be cashed out, and no coin is ever made for one. A buyer's price rounds up and
a seller's down, so the odd coin stays in the stock.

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

// JunkIndex names the central market: an order for it is an order for every
// town's stock at once, and its price is the average of theirs.
const JunkIndex = "index"

// junkMinShares is the fewest shares a purchase may bring from one stock. A
// purchase loses less than one share's price to rounding, so this holds that
// loss under a twentieth and leaves nothing to gain from a price blown up
// around a handful of shares.
const junkMinShares = 20

// Earnings are paid by the time that passed. An elapsed stretch counts for at
// most junkMaxPayMs: a server that was down pays no backlog.
const (
	junkMaxPayMs = int64(60 * 60 * 1000)
	junkDayMs    = int64(24 * 60 * 60 * 1000)
)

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
a changed setting only reaches a stock without shares. Reserve is what the
town earned and has not paid to its shares yet, PaidMs when they were last
paid. Version counts the trades, so a quote names the trade it was made after.
A payment does not count: it only ever lifts the price, by a sliver a minute,
and a quote that refused for it would refuse all the time.
================
*/
type JunkStock struct {
	Division string
	Key      string
	Start    int64
	Depth    int64
	Supply   int64
	Pot      int64
	Reserve  int64
	PaidMs   int64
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

One trade for the character whose lane asks, in Stocks: one town's, or every
town's for an order on the index, which is recorded as Stock. Gold is a buy's budget and
Shares a sale's count. A deposit values each bag row through Value (ok false
leaves the row alone) and must come to Expect, the value the player agreed
to. Version is the sum of the stocks' at the quote.
================
*/
type JunkTradeRequest struct {
	Character  *Character
	Stock      string
	Stocks     []string
	Kind       string
	Version    int64
	Gold       int64
	Shares     int64
	Expect     int64
	Value      func(InventoryRow) (gold int64, ok bool)
	FeePercent int64
	// GrowthPercent is the most a pot takes in of its earnings in a day.
	GrowthPercent int64
	BarMs         int64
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

The gold that buys shares more, rounded up; ok false past JunkMaxPot. The
first shares are bought off the line itself: there is no pot to spread yet.
================
*/
func (s JunkStock) Cost(shares int64) (gold int64, ok bool) {
	below, parts := s.areaParts(s.Supply), s.parts()
	area := s.areaParts(s.Supply + shares)
	area.Sub(area, below)
	if s.Supply > 0 {
		area.Mul(area, big.NewInt(s.Pot))
		parts = below
	}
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

The gold the last shares leave the stock for, rounded down. The very last
ones take everything.
================
*/
func (s JunkStock) Proceeds(shares int64) int64 {
	if s.Supply < 1 {
		return 0
	}
	whole := s.areaParts(s.Supply)
	area := new(big.Int).Sub(whole, s.areaParts(s.Supply-shares))
	area.Mul(area, big.NewInt(s.Pot))
	return area.Quo(area, whole).Int64()
}

/*
================
JunkStock.SharesFor

The most shares a budget buys.
================
*/
func (s JunkStock) SharesFor(gold int64) int64 {
	afford := func(shares int64) bool {
		cost, ok := s.Cost(shares)
		return ok && cost <= gold
	}
	room := JunkMaxPot - s.Supply
	low, high := int64(0), min(int64(1), room)
	for high < room && afford(high) {
		low, high = high, min(2*high, room)
	}
	for low < high {
		middle := low + (high-low+1)/2
		if afford(middle) {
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
	if s.Supply < 1 {
		return s.Start * JunkPriceScale
	}
	// 4 D line(S) = 4 D P + 6 P^2 S, over the same parts as the area.
	start := big.NewInt(s.Start)
	price := new(big.Int).Mul(start, start)
	price.Mul(price, big.NewInt(6))
	price.Mul(price, big.NewInt(s.Supply))
	price.Add(price, new(big.Int).Mul(s.parts(), start))
	price.Mul(price, big.NewInt(s.Pot))
	price.Mul(price, big.NewInt(2*JunkPriceScale))
	area := s.areaParts(s.Supply)
	price.Add(price, area)
	price.Quo(price, area.Mul(area, big.NewInt(2)))
	if !price.IsInt64() {
		return math.MaxInt64
	}
	return price.Int64()
}

/*
================
JunkStock.Paid

The stock once its shares were paid the town's earnings up to nowMs: at most
growthPercent of the pot a day, by the minute, so nobody gains by buying just
before a payday. What is over waits for the next days. A stock nobody owns a
share of is paid nothing, and its earnings wait for its first owners.
================
*/
func (s JunkStock) Paid(nowMs, growthPercent int64) JunkStock {
	elapsed := min(max(nowMs-s.PaidMs, 0), junkMaxPayMs)
	if s.Supply < 1 {
		s.PaidMs = nowMs
		return s
	}
	pay := new(big.Int).Mul(big.NewInt(s.Pot), big.NewInt(growthPercent*elapsed))
	pay.Quo(pay, big.NewInt(100*junkDayMs))
	due := min(s.Reserve, JunkMaxPot-s.Pot)
	if pay.IsInt64() {
		due = min(due, pay.Int64())
	}
	s.Pot, s.Reserve, s.PaidMs = s.Pot+due, s.Reserve-due, nowMs
	return s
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
	if shares < junkMinShares {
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

//============================================================================

/*
================
JunkLeg

One stock's part of an order: the stock and the account's holding, before and
then after, and what crossed between them.
================
*/
type JunkLeg struct {
	Stock   JunkStock
	Holding JunkHolding
	Trade   JunkTrade
}

/*
================
JunkOrder

What an order asks of its legs. Gold is a buy's budget or a deposit's value,
Items a deposit's count, and Shares a sale's in a single stock. An order over
several stocks splits Gold evenly and sells every share of each.
================
*/
type JunkOrder struct {
	Stock         string
	Kind          string
	Gold          int64
	Shares        int64
	Items         int64
	FeePercent    int64
	GrowthPercent int64
	NowMs         int64
}

/*
================
JunkOrder.Settle

Carries the order through its legs and adds them up. The quote and the trade
both come from here. Refused, the legs are left half done: the caller drops
them.
================
*/
func (o JunkOrder) Settle(legs []JunkLeg) (JunkTrade, error) {
	total := JunkTrade{Stock: o.Stock, Kind: o.Kind, Items: o.Items, AtMs: o.NowMs}
	for i := range legs {
		leg := &legs[i]
		leg.Stock, leg.Trade = leg.Stock.Paid(o.NowMs, o.GrowthPercent), JunkTrade{}
		if err := o.settleLeg(leg, i, len(legs)); err != nil {
			return JunkTrade{}, err
		}
		leg.Trade.AtMs = o.NowMs
		total.Gold += leg.Trade.Gold
		total.Fee += leg.Trade.Fee
		total.Shares += leg.Trade.Shares
		total.Price += leg.Stock.Price()
	}
	if total.Shares < 1 {
		return JunkTrade{}, ErrJunkShares
	}
	total.Price /= int64(len(legs))
	return total, nil
}

/*
================
JunkOrder.settleLeg
================
*/
func (o JunkOrder) settleLeg(leg *JunkLeg, index, count int) error {
	gold := o.Gold / int64(count)
	if int64(index) < o.Gold%int64(count) {
		gold++
	}
	var err error
	switch o.Kind {
	case JunkBuy:
		leg.Stock, leg.Trade, err = leg.Stock.Buy(gold)
	case JunkDeposit:
		// The items are not split: the first leg's row counts them.
		items := o.Items
		if index > 0 {
			items = 0
		}
		leg.Stock, leg.Trade, err = leg.Stock.Deposit(gold, items)
	case JunkSell:
		return o.sellLeg(leg, count > 1)
	default:
		return ErrJunkUnavailable
	}
	if err != nil {
		return err
	}
	leg.Holding.Shares += leg.Trade.Shares
	leg.Holding.Cost += leg.Trade.Gold
	return nil
}

/*
================
JunkOrder.sellLeg

A sale takes its part of what the holding cost with it, so the profit the
window shows is always about the shares still held. Selling out of every
stock passes over one without shares and one whose shares are worth no more
than their fee: those stay held.
================
*/
func (o JunkOrder) sellLeg(leg *JunkLeg, every bool) error {
	held, shares := leg.Holding.Shares, o.Shares
	if every {
		shares = held
	}
	if shares > held {
		return ErrJunkShares
	}
	next, trade, err := leg.Stock.Sell(shares, o.FeePercent)
	if every && errors.Is(err, ErrJunkAmount) {
		return nil
	}
	if err != nil {
		return err
	}
	leg.Stock, leg.Trade = next, trade
	// A float keeps the product of two large counts in range; the part is
	// display only, and selling everything takes it all.
	part := int64(float64(leg.Holding.Cost) * (float64(shares) / float64(held)))
	leg.Holding.Shares -= shares
	leg.Holding.Cost = max(leg.Holding.Cost-part, 0)
	return nil
}
