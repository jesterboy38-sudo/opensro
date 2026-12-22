/*
===========================================================================

junk-market.ts - the junk market's publication

Port-only, custom (SRO_JUNK_MARKET on the server, published to the client at
world entry): the original game has no such market. The worker decodes Gori's
answers into these shapes and the window reads them. Prices count in
hundredths of a gold coin, everything else in whole coins or shares.

===========================================================================
*/

export type JunkStockKey = "arrows" | "bolts" | "stones";
export type JunkRange = "day" | "week";
export type JunkTradeKind = "buy" | "deposit" | "sell";
export type JunkOp = "view" | "quote" | "trade";

/*
================
JunkOrder

What a quote is asked for. amount is gold for a buy and shares for a sale; a
deposit takes all of the stock's junk in the bag and leaves it at 0.
================
*/
export interface JunkOrder {
	readonly kind: JunkTradeKind;
	readonly stock: JunkStockKey;
	readonly amount: number;
}

/*
================
JunkRequest

Stock and range pick the graph of the answer. npc is the Gori the window was
opened at. A trade repeats the version and the gold of the quote the player
confirmed.
================
*/
export type JunkRequest =
	| { readonly op: "view"; readonly stock: JunkStockKey; readonly range: JunkRange; }
	| { readonly op: "quote"; readonly npc: number; readonly range: JunkRange; readonly order: JunkOrder; }
	| {
		readonly op: "trade";
		readonly npc: number;
		readonly range: JunkRange;
		readonly order: JunkOrder;
		readonly version: number;
		readonly expect: number;
	};

/*
================
JunkStockView

One stock: its price now and a day ago, the gold it holds and the gold traded
in that day, the account's shares with what they cost and would pay out after
the fee, and the junk of this kind in the bag.
================
*/
export interface JunkStockView {
	readonly key: JunkStockKey;
	readonly price: number;
	readonly before: number;
	readonly pot: number;
	readonly volume: number;
	readonly shares: number;
	readonly cost: number;
	readonly worth: number;
	readonly items: number;
	readonly value: number;
}

/*
================
JunkGraph

Prices at equal steps up to endMs.
================
*/
export interface JunkGraph {
	readonly stock: JunkStockKey;
	readonly range: JunkRange;
	readonly stepMs: number;
	readonly endMs: number;
	readonly points: readonly number[];
}

/*
================
JunkView

goldBuys is false while the operator keeps buying with gold closed.
================
*/
export interface JunkView {
	readonly feePercent: number;
	readonly goldBuys: boolean;
	readonly stocks: readonly JunkStockView[];
	readonly graph: JunkGraph;
}

/*
================
JunkTrade

A trade as quoted or as settled. gold is before the fee; price is the
stock's after it.
================
*/
export interface JunkTrade {
	readonly stock: JunkStockKey;
	readonly kind: JunkTradeKind;
	readonly version: number;
	readonly gold: number;
	readonly fee: number;
	readonly shares: number;
	readonly items: number;
	readonly price: number;
}

/*
================
JunkNotice

The answer to a quote or a trade, or a refusal of either or of a view. trade
is the quote or the settlement, null with a refusal.
================
*/
export interface JunkNotice {
	readonly op: JunkOp;
	readonly ok: boolean;
	readonly code: string;
	readonly trade: JunkTrade | null;
	readonly sequence: number;
}

/*
================
JunkMarketState
================
*/
export interface JunkMarketState {
	readonly view: JunkView | null;
	readonly pending: JunkOp | null;
	readonly notice: JunkNotice | null;
}
