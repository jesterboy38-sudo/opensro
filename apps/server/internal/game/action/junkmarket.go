/*
===========================================================================

junkmarket.go - Gori's junk market in the game world

Port-only, custom (SRO_JUNK_MARKET, off by default): the original game has no
such market. The browser's window rides one control frame (opJunkMarket) both
ways, JSON like the consignment market's: a request names an op, the answer
names the same op. The server only ever answers, so a client that does not
know the frame never receives one.

	view   the towns, the account's shares, the junk in the bag, a graph
	quote  what a trade would do now, with the stock's version
	trade  the quoted trade; a stock that changed since refuses "moved"

An order names a town, or the central market ("index") for all of them at
once: a purchase is split evenly and a cash-out sells everything.

A quote and a trade need Gori in reach. The curve is domain/junkmarket.go's,
the kinds of junk game/junkmarket's, and the settlement one store transaction
(data/store/junkmarket.go). Nothing an NPC shop of this shard sells is taken
(junkSoldInShops), so shares are earned with drops and never with bought goods. The character is always the session's own; the
price, the junk's value and the fee are worked out here and never read from
the request, which only repeats what the player agreed to.

A purchase from a town's shop pays a part of its price to that town's stock
(earnForTown). It is a part of gold the shop just took out of the game, so the
market still makes none.

===========================================================================
*/
package action

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync"

	log "github.com/sirupsen/logrus"
	"opensro.online/server/internal/domain"
	"opensro.online/server/internal/game/enterworld"
	"opensro.online/server/internal/game/item/commerce"
	"opensro.online/server/internal/game/item/grounditem"
	"opensro.online/server/internal/game/item/inventory"
	"opensro.online/server/internal/game/item/wire"
	"opensro.online/server/internal/game/junkmarket"
	"opensro.online/server/internal/transport"
)

// opJunkMarket is the junk market's control frame (client
// commerce-controls.ts JUNK_MARKET_CONTROL). The control numbers below 256
// are allocated one per lane; the client's own lanes end at 22.
const opJunkMarket = 23

// maxJunkRequest bounds a request: five short names and five numbers.
const maxJunkRequest = 256

// junkAnswerVersion is the answer layout.
const junkAnswerVersion = 2

// junkDayMs is the stretch the window's change and volume look back on.
const junkDayMs = int64(24 * 60 * 60 * 1000)

// The ops a request names.
const (
	junkOpView  = "view"
	junkOpQuote = "quote"
	junkOpTrade = "trade"
)

// The refusals the window words (client junk-market-hud.ts).
const (
	junkRefusedUnavailable = "unavailable"
	junkRefusedRequest     = "request"
	junkRefusedBusy        = "busy"
	junkRefusedFar         = "far"
	junkRefusedAmount      = "amount"
	junkRefusedFunds       = "funds"
	junkRefusedShares      = "shares"
	junkRefusedNothing     = "nothing"
	junkRefusedMoved       = "moved"
	junkRefusedFull        = "full"
	junkRefusedClosed      = "closed"
)

/*
================
JunkMarketStore

The market's tables (data/store/junkmarket.go).
================
*/
type JunkMarketStore interface {
	JunkStocks(division string) (map[string]domain.JunkStock, error)
	JunkHoldings(division, account string) (map[string]domain.JunkHolding, error)
	JunkBars(division, stock string, fromMs int64) ([]domain.JunkBar, error)
	JunkTrade(req domain.JunkTradeRequest) (domain.JunkTrade, error)
	JunkEarn(division, stock string, gold int64) error
}

/*
================
JunkMarketDesk

shopGoods names every item the shard's NPC shops sell. It is filled at the
first use (junkSoldInShops), when the roster and the catalogue are complete.
================
*/
type JunkMarketDesk struct {
	Store     JunkMarketStore
	Rules     junkmarket.Rules
	shopOnce  sync.Once
	shopGoods map[string]bool
}

/*
================
junkRequest

One window request. Stock is a town's or the index. Stock and Range pick the graph of every answer that
carries a view. Kind and Amount are a trade's: gold for a buy, shares for a
sale of one town, unread for a deposit, which takes all of the junk in the
bag. Version
and Expect repeat the quote the player confirmed.
================
*/
type junkRequest struct {
	Op      string `json:"op"`
	Npc     uint32 `json:"npc,omitempty"`
	Stock   string `json:"stock"`
	Range   string `json:"range"`
	Kind    string `json:"kind,omitempty"`
	Amount  int64  `json:"amount,omitempty"`
	Version int64  `json:"version,omitempty"`
	Expect  int64  `json:"expect,omitempty"`
}

/*
================
junkStockView

One town's row, or the index's: the average price and the sums of the rest.
Prices count in 1/domain.JunkPriceScale gold. Before is the
price a day ago, Volume the gold traded since. Worth is what cashing out
every share would pay now, after the fee. Coming is what the town earned and
has not paid to its shares yet.
================
*/
type junkStockView struct {
	Key    string `json:"key"`
	Price  int64  `json:"price"`
	Before int64  `json:"before"`
	Pot    int64  `json:"pot"`
	Volume int64  `json:"volume"`
	Shares int64  `json:"shares"`
	Cost   int64  `json:"cost"`
	Worth  int64  `json:"worth"`
	Coming int64  `json:"coming"`
}

/*
================
junkGraphView
================
*/
type junkGraphView struct {
	Stock  string  `json:"stock"`
	Range  string  `json:"range"`
	StepMs int64   `json:"stepMs"`
	EndMs  int64   `json:"endMs"`
	Points []int64 `json:"points"`
}

/*
================
junkView

Stocks holds the towns and the index after them. Items and Value are the junk
in the bag. GoldBuys tells the window whether shares can be bought with gold.
================
*/
type junkView struct {
	FeePercent    int64           `json:"feePercent"`
	CutPercent    int64           `json:"cutPercent"`
	GrowthPercent int64           `json:"growthPercent"`
	GoldBuys      bool            `json:"goldBuys"`
	Items         int64           `json:"items"`
	Value         int64           `json:"value"`
	Stocks        []junkStockView `json:"stocks"`
	Graph         junkGraphView   `json:"graph"`
}

/*
================
junkTradeView

A trade as quoted or as settled, with the version it was quoted at. Gold is before the fee, Price the stock's
after it.
================
*/
type junkTradeView struct {
	Stock   string `json:"stock"`
	Kind    string `json:"kind"`
	Version int64  `json:"version"`
	Gold    int64  `json:"gold"`
	Fee     int64  `json:"fee"`
	Shares  int64  `json:"shares"`
	Items   int64  `json:"items"`
	Price   int64  `json:"price"`
}

/*
================
junkAnswer

The lane's one answer. OK false carries the refusal's code.
================
*/
type junkAnswer struct {
	Version int            `json:"version"`
	Op      string         `json:"op"`
	OK      bool           `json:"ok"`
	Error   string         `json:"error,omitempty"`
	View    *junkView      `json:"view,omitempty"`
	Quote   *junkTradeView `json:"quote,omitempty"`
	Trade   *junkTradeView `json:"trade,omitempty"`
}

//============================================================================

/*
================
registerJunkMarket
================
*/
func (rt *Runtime) registerJunkMarket(hub *transport.Hub) {
	hub.Handle(opJunkMarket, rt.hubHandler(hub, rt.HandleJunkMarket))
}

/*
================
junkFrame
================
*/
func junkFrame(answer junkAnswer) wire.Frame {
	answer.Version = junkAnswerVersion
	payload, err := json.Marshal(answer)
	if err != nil {
		payload = []byte(`{"version":1,"op":"","ok":false,"error":"unavailable"}`)
	}
	return wire.Frame{Opcode: opJunkMarket, Payload: payload}
}

/*
================
junkRefusal
================
*/
func junkRefusal(op, code string) OpResult {
	return OpResult{Frames: []wire.Frame{junkFrame(junkAnswer{Op: op, Error: code})}}
}

/*
================
junkRefusalOf

The code of a refusal by the curve or the store. Any other fault is logged:
the window only learns that the market is unavailable.
================
*/
func junkRefusalOf(op string, err error) OpResult {
	codes := []struct {
		err  error
		code string
	}{
		{domain.ErrJunkAmount, junkRefusedAmount},
		{domain.ErrJunkFunds, junkRefusedFunds},
		{domain.ErrJunkShares, junkRefusedShares},
		{domain.ErrJunkNothing, junkRefusedNothing},
		{domain.ErrJunkMoved, junkRefusedMoved},
		{domain.ErrJunkFull, junkRefusedFull},
		{domain.ErrJunkUnavailable, junkRefusedUnavailable},
	}
	for _, row := range codes {
		if errors.Is(err, row.err) {
			return junkRefusal(op, row.code)
		}
	}
	log.Errorf("action: junk market %s failed: %v", op, err)
	return junkRefusal(op, junkRefusedUnavailable)
}

/*
================
decodeJunkRequest

Strict: an unknown field, trailing data, an unknown op, stock, range or kind
and a number below zero all refuse.
================
*/
func decodeJunkRequest(payload []byte) (junkRequest, bool) {
	var request junkRequest
	if len(payload) == 0 || len(payload) > maxJunkRequest {
		return request, false
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.More() {
		return request, false
	}
	if _, _, ranged := junkmarket.RangeSpan(request.Range); !ranged || junkmarket.StocksOf(request.Stock) == nil {
		return request, false
	}
	if request.Amount < 0 || request.Version < 0 || request.Expect < 0 {
		return request, false
	}
	switch request.Op {
	case junkOpView:
		return request, true
	case junkOpQuote, junkOpTrade:
		return request, request.Kind == domain.JunkBuy || request.Kind == domain.JunkDeposit || request.Kind == domain.JunkSell
	}
	return request, false
}

/*
================
HandleJunkMarket

The session character's request. Every op holds the division lock for the
whole door: the record a trade changes is this lane's to write, and a quote
reads the bag and the stock as one moment.
================
*/
func (rt *Runtime) HandleJunkMarket(division string, character *enterworld.Character, payload []byte) OpResult {
	request, ok := decodeJunkRequest(payload)
	if !ok {
		return junkRefusal(request.Op, junkRefusedRequest)
	}
	if character == nil || rt.JunkMarket == nil {
		return junkRefusal(request.Op, junkRefusedUnavailable)
	}
	unlock := rt.lockDivision(division)
	defer unlock()
	c := rt.findCharacter(division, character.Name)
	if c == nil || c.DeletePending || c.AccountID == "" {
		return junkRefusal(request.Op, junkRefusedUnavailable)
	}
	if request.Op == junkOpView {
		view, err := rt.junkViewOf(division, c, request)
		if err != nil {
			return junkRefusalOf(request.Op, err)
		}
		return OpResult{Frames: []wire.Frame{junkFrame(junkAnswer{Op: request.Op, OK: true, View: view})}}
	}
	if !rt.junkBrokerInReach(division, c, request.Npc) {
		return junkRefusal(request.Op, junkRefusedFar)
	}
	// Quote and trade both: no quote taken while gold was open settles after.
	if request.Kind == domain.JunkBuy && !rt.JunkMarket.Rules.GoldBuys {
		return junkRefusal(request.Op, junkRefusedClosed)
	}
	if rt.marketBagBusy(division, c) {
		return junkRefusal(request.Op, junkRefusedBusy)
	}
	if request.Op == junkOpQuote {
		return rt.junkQuote(division, c, request)
	}
	return rt.junkTrade(division, c, request)
}

/*
================
junkBrokerInReach
================
*/
func (rt *Runtime) junkBrokerInReach(division string, c *enterworld.Character, gid uint32) bool {
	npc, visible := rt.npcForCurrentViewer(division, c, gid)
	return visible && npc.Codename == gachaOperatorCodename && rt.npcWithinHitRange(division, c, npc)
}

//============================================================================

/*
================
junkValue

What a bag row is worth as junk, or ok false for a row the market
does not take: an item the shops sell, a worn item, one that is bound, rented, earned or handed out
free, and one a merchant would not pay for. The price is the merchant's own
before any fortress tax, so every town's Gori pays the same.
================
*/
func (rt *Runtime) junkValue(c *enterworld.Character, row enterworld.InventoryRow) (int64, bool) {
	if row.Slot < int64(inventory.EquipmentSlotEnd) || row.Slot >= int64(inventory.BagEnd(c)) || row.StackCount < 1 {
		return 0, false
	}
	if !junkmarket.IsJunk(row.Codename) || enterworld.FreeGrantItem(row.Codename) {
		return 0, false
	}
	if row.ForgeBound || row.CharacterBound || row.EarnedBought || row.RewardSale || row.AccountSupply ||
		row.WarehouseOwner != "" || row.RentExpiresUnix != 0 {
		return 0, false
	}
	ref, found := rt.deps.ItemReferences().ItemRefByCodename(row.Codename)
	if !found || ref == nil || rt.Commerce == nil || ref.RefObjID != row.RefObjID || !commerceSaleAdmitted(ref) {
		return 0, false
	}
	if rt.junkSoldInShops(row.Codename) {
		return 0, false
	}
	price, _, priced := rt.Commerce.SalePrices(ref, row.MagicOptions, commerce.Tax{})
	if !priced || price < 1 || price > uint64(domain.JunkMaxPot/row.StackCount) {
		return 0, false
	}
	return int64(price) * row.StackCount, true
}

/*
================
junkSoldInShops

Whether any NPC of the shard sells the item, for whatever currency. It reads
the shops' real stock, because an operator's settings add goods to it
(SRO_SHOP_EXTRA_GOODS sells the degree 9 and 10 stones).
================
*/
func (rt *Runtime) junkSoldInShops(codename string) bool {
	desk := rt.JunkMarket
	desk.shopOnce.Do(func() {
		desk.shopGoods = map[string]bool{}
		note := func(_ uint8, offer commerce.Offer) {
			if offer.Ref != nil {
				desk.shopGoods[offer.Ref.Codename] = true
			}
		}
		for _, npc := range rt.NpcRoster {
			rt.eachShopOffer(npc, note)
		}
	})
	return desk.shopGoods[codename]
}

/*
================
junkBag

The count and the worth of the junk in the bag.
================
*/
func (rt *Runtime) junkBag(c *enterworld.Character) (items, value int64) {
	for _, row := range c.MissionInventory {
		if gold, ok := rt.junkValue(c, row); ok {
			items, value = items+row.StackCount, value+gold
		}
	}
	return items, value
}

/*
================
junkViewOf

The towns' rows, their average after them, and the graph of the stock the
request names.
================
*/
func (rt *Runtime) junkViewOf(division string, c *enterworld.Character, request junkRequest) (*junkView, error) {
	desk, nowMs := rt.JunkMarket, rt.Now().UnixMilli()
	legs, err := rt.junkLegs(division, c, junkmarket.Stocks[:])
	if err != nil {
		return nil, err
	}
	stepMs, points, _ := junkmarket.RangeSpan(request.Range)
	view := &junkView{FeePercent: desk.Rules.FeePercent, CutPercent: desk.Rules.CutPercent, GrowthPercent: desk.Rules.GrowthPercent,
		GoldBuys: desk.Rules.GoldBuys, Stocks: make([]junkStockView, 0, len(legs)+1),
		Graph: junkGraphView{Stock: request.Stock, Range: request.Range, StepMs: stepMs, EndMs: nowMs}}
	view.Items, view.Value = rt.junkBag(c)
	var graphs [][]int64
	for _, leg := range legs {
		stock := leg.Stock
		row, err := rt.junkStockViewOf(leg, nowMs)
		if err != nil {
			return nil, err
		}
		view.Stocks = append(view.Stocks, row)
		if request.Stock != stock.Key && request.Stock != domain.JunkIndex {
			continue
		}
		bars, err := desk.Store.JunkBars(division, stock.Key, nowMs-int64(points)*stepMs)
		if err != nil {
			return nil, err
		}
		graphs = append(graphs, junkmarket.GraphOf(bars, stock.Start, stock.Price(), nowMs, stepMs, points))
	}
	view.Stocks = append(view.Stocks, junkIndexView(view.Stocks))
	view.Graph.Points = junkmarket.AverageGraph(graphs)
	return view, nil
}

/*
================
junkLegs

The named stocks as they stand, with the account's shares of each.
================
*/
func (rt *Runtime) junkLegs(division string, c *enterworld.Character, keys []string) ([]domain.JunkLeg, error) {
	stocks, err := rt.JunkMarket.Store.JunkStocks(division)
	if err != nil {
		return nil, err
	}
	held, err := rt.JunkMarket.Store.JunkHoldings(division, c.AccountID)
	if err != nil {
		return nil, err
	}
	legs := make([]domain.JunkLeg, len(keys))
	for i, key := range keys {
		stock, open := stocks[key]
		if !open {
			return nil, domain.ErrJunkUnavailable
		}
		legs[i] = domain.JunkLeg{Stock: stock, Holding: held[key]}
	}
	return legs, nil
}

/*
================
junkStockViewOf
================
*/
func (rt *Runtime) junkStockViewOf(leg domain.JunkLeg, nowMs int64) (junkStockView, error) {
	stock, held, fromMs := leg.Stock, leg.Holding, nowMs-junkDayMs
	bars, err := rt.JunkMarket.Store.JunkBars(stock.Division, stock.Key, fromMs)
	if err != nil {
		return junkStockView{}, err
	}
	view := junkStockView{Key: stock.Key, Price: stock.Price(), Pot: stock.Pot, Shares: held.Shares, Cost: held.Cost, Coming: stock.Reserve,
		Before: stock.Start * domain.JunkPriceScale, Volume: junkmarket.VolumeSince(bars, fromMs)}
	if len(bars) > 0 && bars[0].AtMs < fromMs {
		view.Before = bars[0].Price
	}
	if held.Shares > 0 {
		gold := stock.Proceeds(held.Shares)
		view.Worth = gold - domain.JunkFee(gold, rt.JunkMarket.Rules.FeePercent)
	}
	return view, nil
}

/*
================
junkIndexView
================
*/
func junkIndexView(towns []junkStockView) junkStockView {
	index := junkStockView{Key: domain.JunkIndex}
	for _, town := range towns {
		index.Price += town.Price
		index.Before += town.Before
		index.Pot += town.Pot
		index.Volume += town.Volume
		index.Shares += town.Shares
		index.Cost += town.Cost
		index.Worth += town.Worth
		index.Coming += town.Coming
	}
	index.Price /= int64(len(towns))
	index.Before /= int64(len(towns))
	return index
}

/*
================
earnForTown

Pays a town's stock its part of what one of its shops just took in gold. The
sale has committed; a fault here is logged and costs the town that part.
================
*/
func (rt *Runtime) earnForTown(division, npcCodename string, gold int64) {
	town := junkmarket.TownOf(npcCodename)
	if rt.JunkMarket == nil || town == "" {
		return
	}
	// Hundreds first: no price times a percent leaves int64 this way.
	percent := rt.JunkMarket.Rules.CutPercent
	part := gold/100*percent + gold%100*percent/100
	if part < 1 {
		return
	}
	if err := rt.JunkMarket.Store.JunkEarn(division, town, part); err != nil {
		log.Errorf("action: %s's stock missed %d gold of a sale: %v", town, part, err)
	}
}

//============================================================================

/*
================
junkQuote

What the order would do now. The price, the junk's value and the refusals are
the settlement's own, so a quote the player confirms settles as shown, but for
a minute's earnings, or refuses.
================
*/
func (rt *Runtime) junkQuote(division string, c *enterworld.Character, request junkRequest) OpResult {
	legs, err := rt.junkLegs(division, c, junkmarket.StocksOf(request.Stock))
	if err != nil {
		return junkRefusalOf(request.Op, err)
	}
	rules := rt.JunkMarket.Rules
	order := domain.JunkOrder{Stock: request.Stock, Kind: request.Kind, FeePercent: rules.FeePercent,
		GrowthPercent: rules.GrowthPercent, NowMs: rt.Now().UnixMilli()}
	switch request.Kind {
	case domain.JunkBuy:
		if uint64(request.Amount) > goldOf(c) {
			return junkRefusal(request.Op, junkRefusedFunds)
		}
		order.Gold = request.Amount
	case domain.JunkDeposit:
		order.Items, order.Gold = rt.junkBag(c)
		if order.Items == 0 {
			return junkRefusal(request.Op, junkRefusedNothing)
		}
	case domain.JunkSell:
		order.Shares = request.Amount
	}
	var version int64
	for _, leg := range legs {
		version += leg.Stock.Version
	}
	trade, err := order.Settle(legs)
	if err != nil {
		return junkRefusalOf(request.Op, err)
	}
	return OpResult{Frames: []wire.Frame{junkFrame(junkAnswer{Op: request.Op, OK: true, Quote: junkTradeViewOf(trade, version)})}}
}

/*
================
junkTradeViewOf
================
*/
func junkTradeViewOf(trade domain.JunkTrade, version int64) *junkTradeView {
	return &junkTradeView{Stock: trade.Stock, Kind: trade.Kind, Version: version, Gold: trade.Gold, Fee: trade.Fee,
		Shares: trade.Shares, Items: trade.Items, Price: trade.Price}
}

/*
================
junkTrade

Settles the quoted trade, then empties a deposit's slots with the native drop
result (as a market listing does), sends the new gold balance and answers
with a fresh view. The trade has committed by then: a view that fails is left
out rather than told as a refusal.
================
*/
func (rt *Runtime) junkTrade(division string, c *enterworld.Character, request junkRequest) OpResult {
	rules := rt.JunkMarket.Rules
	order := domain.JunkTradeRequest{Character: c, Stock: request.Stock, Stocks: junkmarket.StocksOf(request.Stock),
		Kind: request.Kind, Version: request.Version, Expect: request.Expect, FeePercent: rules.FeePercent,
		GrowthPercent: rules.GrowthPercent, BarMs: junkmarket.BarMs}
	switch request.Kind {
	case domain.JunkBuy:
		order.Gold = request.Amount
	case domain.JunkSell:
		order.Shares = request.Amount
	case domain.JunkDeposit:
		// Any item operation supersedes a pickup approach in flight.
		rt.Pending.Clear(grounditem.PendingKey(division, c.Name))
		order.Value = func(row domain.InventoryRow) (int64, bool) { return rt.junkValue(c, row) }
	}
	trade, err := rt.JunkMarket.Store.JunkTrade(order)
	if err != nil {
		return junkRefusalOf(request.Op, err)
	}
	frames := make([]wire.Frame, 0, len(trade.Slots)+3)
	for _, slot := range trade.Slots {
		frames = append(frames, wire.Frame{Opcode: wire.OpItemMoveResponse, Payload: wire.EncodeGroundDropResult(uint8(slot))})
	}
	if request.Kind == domain.JunkDeposit {
		frames = append(frames, rt.updateQuestInventory(c)...)
	} else {
		frames = append(frames, goldFrame(c))
	}
	answer := junkAnswer{Op: request.Op, OK: true, Trade: junkTradeViewOf(trade, request.Version)}
	view, err := rt.junkViewOf(division, c, request)
	if err != nil {
		log.Errorf("action: junk market view after a trade failed: %v", err)
	}
	answer.View = view
	return OpResult{Frames: append(frames, junkFrame(answer))}
}
