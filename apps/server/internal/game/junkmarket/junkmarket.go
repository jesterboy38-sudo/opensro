/*
===========================================================================

junkmarket.go - what the junk market trades, its settings and its graph

Port-only, custom (SRO_JUNK_MARKET, off by default): Gori, the Magic POP
operator of the towns, runs a market in the towns. Each town is a stock. The
drops players leave on the ground buy its shares at their shop price, gold
buys them too once the operator opens that door, and a part of what players
spend in a town's shops is paid to those who hold its shares. A cash-out is
paid only from the gold the stock holds, less a fee that leaves the game
(domain/junkmarket.go has the price, data/store/junkmarket.go the trade).

This package owns the list of towns and whose shops earn for which, which
item is junk, the operator's settings, and the points of the price graph.

===========================================================================
*/
package junkmarket

import (
	"fmt"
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

// The towns' stocks.
const (
	Jangan         = "jangan"
	Donwhang       = "donwhang"
	Hotan          = "hotan"
	Samarkand      = "samarkand"
	Constantinople = "constantinople"
)

// Stocks lists every stock, in the order the window shows them.
var Stocks = [...]string{Jangan, Donwhang, Hotan, Samarkand, Constantinople}

// townPrefixes name each town's NPCs (characterdata codenames). The other
// prefixes are the thief den, the outposts and the special merchants.
var townPrefixes = map[string]string{
	"NPC_CH_": Jangan, "NPC_WC_": Donwhang, "NPC_KT_": Hotan, "NPC_CA_": Samarkand, "NPC_EU_": Constantinople,
}

// BarMs is the stretch of time one stored price bar covers.
const BarMs = int64(15 * time.Minute / time.Millisecond)

// The graph's ranges.
const (
	RangeDay  = "day"
	RangeWeek = "week"
)

// The item codenames that can be junk; a shard takes only those its shops do
// not sell (action/junkmarket.go). A stone and the tablet it is made from go
// alike. The magic ones are those that drop everywhere: Luck, Steady (SOLID),
// Immortal (ATHANASIA) and Astral are left out, as players keep those. The
// tablets are the junk of high levels, whose stones a shop may sell.
const (
	attrStonePrefix   = "ITEM_ETC_ARCHEMY_ATTRSTONE_"
	attrTabletPrefix  = "ITEM_ETC_ARCHEMY_ATTRTABLET_"
	magicStonePrefix  = "ITEM_ETC_ARCHEMY_MAGICSTONE_"
	magicTabletPrefix = "ITEM_ETC_ARCHEMY_MAGICTABLET_"
	speedTabletPrefix = "ITEM_ETC_ARCHEMY_POTIONTABLET_SPEED_"
	// The monster parts, and the elements a rondo breaks gear and parts into.
	materialPrefix = "ITEM_ETC_ARCHEMY_MATERIAL_"
	elementPrefix  = "ITEM_ETC_ARCHEMY_ELEMENT_"
)

// The special recovery potions (grains) monsters drop.
var specialPotions = map[string]bool{
	"ITEM_ETC_HP_SPOTION_01": true, "ITEM_ETC_MP_SPOTION_01": true, "ITEM_ETC_ALL_SPOTION_01": true,
}

var commonMagicKinds = map[string]bool{
	"STR": true, "INT": true, "HP": true, "MP": true, "ER": true, "HR": true, "DUR": true, "EVADE_BLOCK": true,
	"EVADE_CRITICAL": true, "FROSTBITE": true, "ESHOCK": true, "BURN": true, "POISON": true, "ZOMBIE": true,
}

// The default rules, and the bounds a setting is held to. The depth is
// several full bags of monster parts, a stack of 250 of which is worth about
// 0.1 to 0.3 million gold in the shipped data: one player's haul moves a price
// and does not run away with it.
const (
	defaultStart  = 1
	defaultDepth  = 10_000_000
	defaultFee    = 5
	defaultCut    = 5
	defaultGrowth = 10
	maxStart      = 1_000_000
	minDepth      = 1_000
	maxDepth      = domain.JunkMaxPot
	maxFee        = 50
	// A merchant buys back at half its price or less, and at three quarters
	// under a fortress owner's tax cut, so a cut held to a fifth can never
	// make buying and reselling goods pay for whoever owns the town's shares.
	maxCut    = 20
	maxGrowth = 100
	// The gold setting's two values: buying with gold closed or open.
	goldClosed = 0
	goldOpen   = 1
)

/*
================
Rules

Start is a stock's first price in gold, Depth the gold that doubles it, and
FeePercent the part of a cash-out that leaves the game. CutPercent is the part
of a town's shop sales its stock earns, and GrowthPercent the most a stock
takes in of its earnings in a day; the rest waits. GoldBuys opens buying
shares with gold. It is closed by default, so that a new market starts on junk
alone; handing in and cashing out never close.
================
*/
type Rules struct {
	Start         int64
	Depth         int64
	FeePercent    int64
	CutPercent    int64
	GrowthPercent int64
	GoldBuys      bool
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

"start=1,depth=10000000,fee=5,cut=5,growth=10,gold=0", any subset; an unknown
name, a repeated one or a number out of bounds is an error, so a typo stops
the boot.
================
*/
func ParseRules(text string) (Rules, error) {
	rules := Rules{Start: defaultStart, Depth: defaultDepth, FeePercent: defaultFee, CutPercent: defaultCut, GrowthPercent: defaultGrowth}
	if strings.TrimSpace(text) == "" {
		return rules, nil
	}
	gold := int64(goldClosed)
	settings := map[string]struct {
		target    *int64
		low, high int64
	}{
		"start":  {&rules.Start, 1, maxStart},
		"depth":  {&rules.Depth, minDepth, maxDepth},
		"fee":    {&rules.FeePercent, 0, maxFee},
		"cut":    {&rules.CutPercent, 0, maxCut},
		"growth": {&rules.GrowthPercent, 1, maxGrowth},
		"gold":   {&gold, goldClosed, goldOpen},
	}
	seen := map[string]bool{}
	for _, part := range strings.Split(text, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		name = strings.ToLower(strings.TrimSpace(name))
		number, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || seen[name] {
			return rules, fmt.Errorf("%s: %q is not name=number, once each", EnvRules, part)
		}
		seen[name] = true
		setting, known := settings[name]
		if !known {
			return rules, fmt.Errorf("%s: unknown name %q (known: start, depth, fee, cut, growth, gold)", EnvRules, name)
		}
		if number < setting.low || number > setting.high {
			return rules, fmt.Errorf("%s: %s=%d is outside %d..%d", EnvRules, name, number, setting.low, setting.high)
		}
		*setting.target = number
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
		stocks[i] = domain.JunkStock{Division: division, Key: key, Start: r.Start, Depth: r.Depth}
	}
	return stocks
}

/*
================
StocksOf

The stocks an order's name stands for: a town's own, every one for the
central market, or none for an unknown name.
================
*/
func StocksOf(name string) []string {
	if name == domain.JunkIndex {
		return Stocks[:]
	}
	for i, key := range Stocks {
		if key == name {
			return Stocks[i : i+1]
		}
	}
	return nil
}

/*
================
TownOf

The town whose stock earns from this NPC's sales, or "" for one that stands
outside the five towns.
================
*/
func TownOf(npcCodename string) string {
	for prefix, town := range townPrefixes {
		if strings.HasPrefix(npcCodename, prefix) {
			return town
		}
	}
	return ""
}

/*
================
IsJunk

Whether an item is of a kind the market takes. Arrows and bolts are not:
every smith sells them.
================
*/
func IsJunk(codename string) bool {
	if specialPotions[codename] {
		return true
	}
	for _, prefix := range [...]string{speedTabletPrefix, materialPrefix, elementPrefix} {
		if strings.HasPrefix(codename, prefix) {
			return true
		}
	}
	for _, prefix := range [...]string{attrStonePrefix, attrTabletPrefix} {
		if name, found := strings.CutPrefix(codename, prefix); found {
			return alchemyKind(name) != ""
		}
	}
	for _, prefix := range [...]string{magicStonePrefix, magicTabletPrefix} {
		if name, found := strings.CutPrefix(codename, prefix); found {
			return commonMagicKinds[alchemyKind(name)]
		}
	}
	return false
}

/*
================
alchemyKind

A stone's or tablet's name without its degree ("STR_09" is STR), or "" when it
carries none: an event or shop copy names itself otherwise.
================
*/
func alchemyKind(name string) string {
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
bar repeats the price before it, and time before the first bar shows the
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
AverageGraph

The central market's points: the average of the towns' own.
================
*/
func AverageGraph(graphs [][]int64) []int64 {
	average := make([]int64, len(graphs[0]))
	for i := range average {
		for _, graph := range graphs {
			average[i] += graph[i]
		}
		average[i] /= int64(len(graphs))
	}
	return average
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
