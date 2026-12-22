/*
===========================================================================

junkmarket.go - what the junk market trades, its settings and its graph

Port-only, custom (SRO_JUNK_MARKET, off by default): Gori, the Magic POP
operator of the towns, runs a market in the drops players leave on the
ground. Each kind of junk is a stock. Junk is taken at its shop price, gold
buys the same shares once the operator opens that door, and a cash-out is paid only from the gold the stock
holds, less a fee that leaves the game (domain/junkmarket.go has the curve,
data/store/junkmarket.go the trade).

This package owns the list of stocks and which item belongs to which, the
operator's settings, and the points of the price graph.

===========================================================================
*/
package junkmarket

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"opensro.online/server/internal/domain"
)

// Env switches the market on; EnvRules replaces parts of its default rules.
const (
	Env      = "SRO_JUNK_MARKET"
	EnvRules = "SRO_JUNK_MARKET_RULES"
)

// The stocks, in the order the window shows them.
const (
	StockArrows = "arrows"
	StockBolts  = "bolts"
	StockStones = "stones"
)

// stockCount is how many stocks there are.
const stockCount = 3

// Stocks lists every stock.
var Stocks = [stockCount]string{StockArrows, StockBolts, StockStones}

// defaultDepths are the stocks' depths, in the order of Stocks. An arrow or a
// bolt is worth one gold in a shop and a stone some thousands (3,750 to
// 62,561 in the shipped data), so each depth is sized to its own junk: about
// a hundred full stacks of arrows, or some fifty stones of the 8th degree,
// double a price.
var defaultDepths = [stockCount]int64{25_000, 25_000, 1_500_000}

// BarMs is the stretch of time one stored price bar covers.
const BarMs = int64(15 * time.Minute / time.Millisecond)

// The graph's ranges.
const (
	RangeDay  = "day"
	RangeWeek = "week"
)

// The item codenames a stock takes. The starter kit's own arrows and bolts
// end in _DEF and are not among them. The magic stones are the ones that
// drop everywhere: Luck, Steady (SOLID), Immortal (ATHANASIA) and Astral are
// left out, as players keep those.
const (
	arrowCodename   = "ITEM_ETC_AMMO_ARROW_01"
	boltCodename    = "ITEM_ETC_AMMO_BOLT_01"
	attrStonePrefix = "ITEM_ETC_ARCHEMY_ATTRSTONE_"
	magicPrefix     = "ITEM_ETC_ARCHEMY_MAGICSTONE_"
)

var commonMagicStones = map[string]bool{
	"STR": true, "INT": true, "HP": true, "MP": true, "ER": true, "HR": true, "DUR": true, "EVADE_BLOCK": true,
	"EVADE_CRITICAL": true, "FROSTBITE": true, "ESHOCK": true, "BURN": true, "POISON": true, "ZOMBIE": true,
}

// The default rules, and the bounds a setting is held to.
const (
	defaultStart = 1
	defaultFee   = 5
	maxStart     = 1_000_000
	minDepth     = 1_000
	maxDepth     = domain.JunkMaxPot
	maxFee       = 50
	// The gold setting's two values: buying with gold closed or open.
	goldClosed = 0
	goldOpen   = 1
)

/*
================
Rules

Start is a stock's first price in gold, Depths the gold that doubles it for
each of Stocks, and FeePercent the part of a cash-out that leaves the game.
GoldBuys opens buying shares with gold. It is closed by default, so that a
new market starts on junk alone; handing in and cashing out never close.
================
*/
type Rules struct {
	Start      int64
	Depths     [stockCount]int64
	FeePercent int64
	GoldBuys   bool
}

/*
================
Enabled
================
*/
func Enabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "1", "true":
		return true
	}
	return false
}

/*
================
ParseRules

"start=1,arrows=25000,bolts=25000,stones=1500000,fee=5,gold=0", any subset; an unknown name, a repeated one
or a number out of bounds is an error, so a typo stops the boot.
================
*/
func ParseRules(text string) (Rules, error) {
	rules := Rules{Start: defaultStart, Depths: defaultDepths, FeePercent: defaultFee}
	if strings.TrimSpace(text) == "" {
		return rules, nil
	}
	gold := int64(goldClosed)
	seen := map[string]bool{}
	for _, part := range strings.Split(text, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		name = strings.ToLower(strings.TrimSpace(name))
		number, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || seen[name] {
			return rules, fmt.Errorf("%s: %q is not name=number, once each", EnvRules, part)
		}
		seen[name] = true
		var target *int64
		low, high := int64(1), int64(maxStart)
		switch name {
		case "start":
			target = &rules.Start
		case StockArrows, StockBolts, StockStones:
			target, low, high = &rules.Depths[slices.Index(Stocks[:], name)], minDepth, maxDepth
		case "fee":
			target, low, high = &rules.FeePercent, 0, maxFee
		case "gold":
			target, low, high = &gold, goldClosed, goldOpen
		default:
			return rules, fmt.Errorf("%s: unknown name %q (known: start, arrows, bolts, stones, fee, gold)", EnvRules, name)
		}
		if number < low || number > high {
			return rules, fmt.Errorf("%s: %s=%d is outside %d..%d", EnvRules, name, number, low, high)
		}
		*target = number
	}
	rules.GoldBuys = gold == goldOpen
	return rules, nil
}

/*
================
Rules.Opening

Every stock of a division as the rules open it.
================
*/
func (r Rules) Opening(division string) []domain.JunkStock {
	stocks := make([]domain.JunkStock, len(Stocks))
	for i, key := range Stocks {
		stocks[i] = domain.JunkStock{Division: division, Key: key, Start: r.Start, Depth: r.Depths[i]}
	}
	return stocks
}

/*
================
StockOf

The stock an item is junk of, or "" for one the market does not take.
================
*/
func StockOf(codename string) string {
	switch codename {
	case arrowCodename:
		return StockArrows
	case boltCodename:
		return StockBolts
	}
	if name, found := strings.CutPrefix(codename, attrStonePrefix); found && stoneKind(name) != "" {
		return StockStones
	}
	if name, found := strings.CutPrefix(codename, magicPrefix); found && commonMagicStones[stoneKind(name)] {
		return StockStones
	}
	return ""
}

/*
================
stoneKind

A stone's name without its degree ("STR_09" is STR), or "" when it carries
none: an event or shop copy names itself otherwise.
================
*/
func stoneKind(name string) string {
	cut := strings.LastIndexByte(name, '_')
	if cut < 1 {
		return ""
	}
	if _, err := strconv.ParseUint(name[cut+1:], 10, 8); err != nil {
		return ""
	}
	return name[:cut]
}

//============================================================================

/*
================
RangeSpan

A range's step and point count, or ok false for an unknown range.
================
*/
func RangeSpan(name string) (stepMs int64, points int, ok bool) {
	switch name {
	case RangeDay:
		return BarMs, 24 * 4, true
	case RangeWeek:
		return 4 * BarMs, 7 * 24, true
	}
	return 0, 0, false
}

/*
================
GraphOf

Resamples a stock's bars into a range that ends at nowMs. A step without a
trade repeats the price before it, and time before the first bar shows the
opening price. The last point is the live price.
================
*/
func GraphOf(bars []domain.JunkBar, opening, live, nowMs, stepMs int64, points int) []int64 {
	graph := make([]int64, points)
	price, next := opening*domain.JunkPriceScale, 0
	for i := range graph {
		end := nowMs - int64(points-1-i)*stepMs
		for next < len(bars) && bars[next].AtMs+BarMs <= end {
			price = bars[next].Price
			next++
		}
		graph[i] = price
	}
	graph[points-1] = live
	return graph
}

/*
================
VolumeSince
================
*/
func VolumeSince(bars []domain.JunkBar, fromMs int64) int64 {
	var volume int64
	for _, bar := range bars {
		if bar.AtMs >= fromMs {
			volume += bar.Volume
		}
	}
	return volume
}
