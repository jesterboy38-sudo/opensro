/*
===========================================================================

junkmarket.go - Gori's junk market in the game world

Port-only, custom (SRO_JUNK_MARKET, off by default): the original game has no
such market. The browser's window rides one control frame (opJunkMarket) both
ways, JSON like the consignment market's: a request names an op, the answer
names the same op. The server only ever answers, so a client that does not
know the frame never receives one.

	view   the stocks, the account's shares, the junk in the bag, a graph
	quote  what a trade would do now, with the stock's version
	trade  the quoted trade; a stock that changed since refuses "moved"

A quote and a trade need Gori in reach. The curve is domain/junkmarket.go's,
the list of junk game/junkmarket's, and the settlement one store transaction
(data/store/junkmarket.go). The character is always the session's own; the
price, the junk's value and the fee are worked out here and never read from
the request, which only repeats what the player agreed to.

===========================================================================
*/
package action

import (
	"bytes"
	"encoding/json"
	"errors"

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
const junkAnswerVersion = 1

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
}

/*
================
JunkMarketDesk
================
*/
type JunkMarketDesk struct {
	Store JunkMarketStore
	Rules junkmarket.Rules
}

/*
================
junkRequest

One window request. Stock and Range pick the graph of every answer that
carries a view. Kind and Amount are a trade's: gold for a buy, shares for a
sale, unread for a deposit, which takes all of that junk in the bag. Version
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

One stock's tab. Prices count in 1/domain.JunkPriceScale gold. Before is the
price a day ago, Volume the gold traded since. Worth is what cashing out
every share would pay now, after the fee. Items and Value are the junk in
the bag.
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
	Items  int64  `json:"items"`
	Value  int64  `json:"value"`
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

GoldBuys tells the window whether shares can be bought with gold.
================
*/
type junkView struct {
	FeePercent int64           `json:"feePercent"`
	GoldBuys   bool            `json:"goldBuys"`
	Stocks     []junkStockView `json:"stocks"`
	Graph      junkGraphView   `json:"graph"`
}

/*
================
junkTradeView

A trade as quoted or as settled. Gold is before the fee, Price the stock's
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
	known := false
	for _, key := range junkmarket.Stocks {
		known = known || key == request.Stock
	}
	if _, _, ranged := junkmarket.RangeSpan(request.Range); !known || !ranged {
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

What a bag row is worth as junk of a stock, or ok false for a row the market
does not take: a worn item, one that is bound, rented, earned or handed out
free, and one a merchant would not pay for. The price is the merchant's own
before any fortress tax, so every town's Gori pays the same.
================
*/
func (rt *Runtime) junkValue(c *enterworld.Character, row enterworld.InventoryRow, stock string) (int64, bool) {
	if row.Slot < int64(inventory.EquipmentSlotEnd) || row.Slot >= int64(inventory.BagEnd(c)) || row.StackCount < 1 {
		return 0, false
	}
	if junkmarket.StockOf(row.Codename) != stock || enterworld.FreeGrantItem(row.Codename) {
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
	price, _, priced := rt.Commerce.SalePrices(ref, row.MagicOptions, commerce.Tax{})
	if !priced || price < 1 || price > uint64(domain.JunkMaxPot/row.StackCount) {
		return 0, false
	}
	return int64(price) * row.StackCount, true
}

/*
================
junkBag

The count and the worth of a stock's junk in the bag.
================
*/
func (rt *Runtime) junkBag(c *enterworld.Character, stock string) (items, value int64) {
	for _, row := range c.MissionInventory {
		if gold, ok := rt.junkValue(c, row, stock); ok {
			items, value = items+row.StackCount, value+gold
		}
	}
	return items, value
}

/*
================
junkViewOf
================
*/
func (rt *Runtime) junkViewOf(division string, c *enterworld.Character, request junkRequest) (*junkView, error) {
	desk, nowMs := rt.JunkMarket, rt.Now().UnixMilli()
	stocks, err := desk.Store.JunkStocks(division)
	if err != nil {
		return nil, err
	}
	held, err := desk.Store.JunkHoldings(division, c.AccountID)
	if err != nil {
		return nil, err
	}
	view := &junkView{FeePercent: desk.Rules.FeePercent, GoldBuys: desk.Rules.GoldBuys, Stocks: make([]junkStockView, 0, len(junkmarket.Stocks))}
	for _, key := range junkmarket.Stocks {
		stock, open := stocks[key]
		if !open {
			return nil, domain.ErrJunkUnavailable
		}
		row, err := rt.junkStockViewOf(c, stock, held[key], nowMs)
		if err != nil {
			return nil, err
		}
		view.Stocks = append(view.Stocks, row)
	}
	stepMs, points, _ := junkmarket.RangeSpan(request.Range)
	bars, err := desk.Store.JunkBars(division, request.Stock, nowMs-int64(points)*stepMs)
	if err != nil {
		return nil, err
	}
	stock := stocks[request.Stock]
	view.Graph = junkGraphView{Stock: request.Stock, Range: request.Range, StepMs: stepMs, EndMs: nowMs,
		Points: junkmarket.GraphOf(bars, stock.Start, stock.Price(), nowMs, stepMs, points)}
	return view, nil
}

/*
================
junkStockViewOf
================
*/
func (rt *Runtime) junkStockViewOf(c *enterworld.Character, stock domain.JunkStock, held domain.JunkHolding, nowMs int64) (junkStockView, error) {
	fromMs := nowMs - junkDayMs
	bars, err := rt.JunkMarket.Store.JunkBars(stock.Division, stock.Key, fromMs)
	if err != nil {
		return junkStockView{}, err
	}
	view := junkStockView{Key: stock.Key, Price: stock.Price(), Pot: stock.Pot, Shares: held.Shares, Cost: held.Cost,
		Before: stock.Start * domain.JunkPriceScale, Volume: junkmarket.VolumeSince(bars, fromMs)}
	if len(bars) > 0 && bars[0].AtMs < fromMs {
		view.Before = bars[0].Price
	}
	if held.Shares > 0 {
		gold := stock.Proceeds(held.Shares)
		view.Worth = gold - domain.JunkFee(gold, rt.JunkMarket.Rules.FeePercent)
	}
	view.Items, view.Value = rt.junkBag(c, stock.Key)
	return view, nil
}

//============================================================================

/*
================
junkQuote

What the trade would do at the stock's price now. The curve, the junk's
value and the refusals are the settlement's own, so a quote the player
confirms settles exactly as shown or refuses.
================
*/
func (rt *Runtime) junkQuote(division string, c *enterworld.Character, request junkRequest) OpResult {
	stocks, err := rt.JunkMarket.Store.JunkStocks(division)
	if err != nil {
		return junkRefusalOf(request.Op, err)
	}
	stock, open := stocks[request.Stock]
	if !open {
		return junkRefusal(request.Op, junkRefusedUnavailable)
	}
	var trade domain.JunkTrade
	switch request.Kind {
	case domain.JunkBuy:
		if uint64(request.Amount) > goldOf(c) {
			return junkRefusal(request.Op, junkRefusedFunds)
		}
		_, trade, err = stock.Buy(request.Amount)
	case domain.JunkDeposit:
		items, value := rt.junkBag(c, stock.Key)
		if items == 0 {
			return junkRefusal(request.Op, junkRefusedNothing)
		}
		_, trade, err = stock.Deposit(value, items)
	case domain.JunkSell:
		held, heldErr := rt.JunkMarket.Store.JunkHoldings(division, c.AccountID)
		if heldErr != nil {
			return junkRefusalOf(request.Op, heldErr)
		}
		if request.Amount > held[stock.Key].Shares {
			return junkRefusal(request.Op, junkRefusedShares)
		}
		_, trade, err = stock.Sell(request.Amount, rt.JunkMarket.Rules.FeePercent)
	}
	if err != nil {
		return junkRefusalOf(request.Op, err)
	}
	return OpResult{Frames: []wire.Frame{junkFrame(junkAnswer{Op: request.Op, OK: true, Quote: junkTradeViewOf(trade, stock.Version)})}}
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
	order := domain.JunkTradeRequest{Character: c, Stock: request.Stock, Kind: request.Kind, Version: request.Version,
		Expect: request.Expect, FeePercent: rt.JunkMarket.Rules.FeePercent, BarMs: junkmarket.BarMs}
	switch request.Kind {
	case domain.JunkBuy:
		order.Gold = request.Amount
	case domain.JunkSell:
		order.Shares = request.Amount
	case domain.JunkDeposit:
		// Any item operation supersedes a pickup approach in flight.
		rt.Pending.Clear(grounditem.PendingKey(division, c.Name))
		order.Value = func(row domain.InventoryRow) (int64, bool) { return rt.junkValue(c, row, request.Stock) }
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
	answer := junkAnswer{Op: request.Op, OK: true, Trade: junkTradeViewOf(trade, request.Version+1)}
	view, err := rt.junkViewOf(division, c, request)
	if err != nil {
		log.Errorf("action: junk market view after a trade failed: %v", err)
	}
	answer.View = view
	return OpResult{Frames: append(frames, junkFrame(answer))}
}
