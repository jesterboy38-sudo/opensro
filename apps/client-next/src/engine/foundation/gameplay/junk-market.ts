/*
===========================================================================

junk-market.ts - the junk market's wire and wording

Port-only, custom (SRO_JUNK_MARKET): the original game has no such market.
Requests and answers ride JUNK_MARKET_CONTROL as JSON (server
internal/game/action/junkmarket.go). createJunkMarket sends one request at a
time, decodes each answer as a whole and keeps what the window shows. The
gold, the junk and the shares are the server's: nothing here moves any of
them. Junk that is handed in leaves the bag as the native drop result and the
gold arrives as the native balance, so both follow their usual paths.

===========================================================================
*/
import type {
	JunkGraph,
	JunkMarketState,
	JunkNotice,
	JunkOp,
	JunkOrder,
	JunkRange,
	JunkRequest,
	JunkStockKey,
	JunkStockView,
	JunkTrade,
	JunkTradeKind,
	JunkView
} from "@/engine/contracts/junk-market";
import { MAX_RECORDED_DEGRADATIONS } from "../session/degradation-record";
import { commerceInteger } from "./commerce";
import { JUNK_MARKET_CONTROL } from "./commerce-controls";

// The answer layout this client reads (action junkmarket.go junkAnswerVersion).
const JUNK_ANSWER_VERSION = 2;
// An answer is six stocks and at most a week of points.
const JUNK_ANSWER_LIMIT = 65536;
const JUNK_POINT_LIMIT = 1024;
const JUNK_ERROR_LIMIT = 32;
// A request answered by nothing within this long frees the window again.
const JUNK_REQUEST_TIMEOUT_MS = 15000;
// The most gold a stock holds (domain junkmarket.go JunkMaxPot): no amount
// past it is worth sending.
export const JUNK_MAX_AMOUNT = 1_000_000_000_000_000;
// The digits an amount field takes: twelve, as the consignment market's.
export const JUNK_AMOUNT_DIGITS = 12;
// The parts of a coin a price counts in (domain JunkPriceScale).
export const JUNK_PRICE_SCALE = 100;

export const JUNK_STOCKS = [ "index", "jangan", "donwhang", "hotan", "samarkand", "constantinople" ] as const;
export const JUNK_RANGES = [ "day", "week" ] as const;
const JUNK_KINDS = [ "buy", "deposit", "sell" ] as const;
const JUNK_OPS = [ "view", "quote", "trade" ] as const;

// What each refusal tells the player (action junkmarket.go).
const JUNK_REFUSALS = {
	"unavailable": "The junk market is closed right now.",
	"request": "That request could not be sent.",
	"busy": "Close your stall or exchange first.",
	"far": "Go back to Gori to trade.",
	"amount": "That is too little. Try a larger amount.",
	"funds": "You do not have enough gold.",
	"shares": "You do not have that many shares.",
	"nothing": "You have no junk in your inventory.",
	"moved": "The market changed. Check the new numbers.",
	"full": "This stock cannot take any more gold.",
	"closed": "Buying with gold is not open yet."
} as const;

/*
================
junkRefusalText
================
*/
export function junkRefusalText( code: string ): string {
	return (JUNK_REFUSALS as Readonly<Record<string, string>>)[code] ?? JUNK_REFUSALS.unavailable;
}

/*
================
junkPriceText

A price with its two decimals and thousands separators.
================
*/
export function junkPriceText( price: number ): string {
	const [whole = "0", part = "00"] = (Math.max( 0, price ) / JUNK_PRICE_SCALE).toFixed( 2 ).split( "." );
	return whole.replace( /\B(?=(\d{3})+(?!\d))/g, "," ) + "." + part;
}

/*
================
junkChangeText

The move from one price to another as a signed percentage.
================
*/
export function junkChangeText( before: number, now: number ): string {
	const change = before > 0 ? (now - before) * 100 / before : 0;
	return `${change >= 0 ? "+" : ""}${change.toFixed( 1 )}%`;
}

/*
================
junkRequestPayload

The wire body, or an Error for one the server would refuse anyway: the
window never builds one.
================
*/
export function junkRequestPayload( request: JunkRequest ): Uint8Array {
	if ( request.op === "view" ) {
		return new TextEncoder().encode( JSON.stringify( request ) );
	}
	const { kind, stock, amount } = request.order;
	commerceInteger( amount, JUNK_MAX_AMOUNT, kind === "deposit" ? 0 : 1 );
	return new TextEncoder().encode( JSON.stringify( {
		op: request.op,
		npc: commerceInteger( request.npc, 0xffffffff, 1 ),
		stock,
		range: request.range,
		kind,
		amount,
		...(request.op === "trade" ? { version: request.version, expect: request.expect } : {})
	} ) );
}

// ============================================================================

/*
================
oneOf

A wire word that must be one of a list.
================
*/
function oneOf<T extends string>( list: readonly T[], value: unknown ): T {
	if ( !(list as readonly unknown[]).includes( value ) ) throw Error( "Invalid junk market word" );
	return value as T;
}

/*
================
record
================
*/
function record( value: unknown ): Record<string, unknown> {
	if ( !value || typeof value !== "object" ) throw Error( "Invalid junk market record" );
	return value as Record<string, unknown>;
}

/*
================
count
================
*/
function count( value: unknown ): number {
	return commerceInteger( value, Number.MAX_SAFE_INTEGER );
}

/*
================
decodeStock
================
*/
function decodeStock( value: unknown ): JunkStockView {
	const s = record( value );
	return {
		key: oneOf( JUNK_STOCKS, s.key ),
		price: count( s.price ),
		before: count( s.before ),
		pot: count( s.pot ),
		volume: count( s.volume ),
		shares: count( s.shares ),
		cost: count( s.cost ),
		worth: count( s.worth ),
		coming: count( s.coming )
	};
}

/*
================
decodeGraph
================
*/
function decodeGraph( value: unknown ): JunkGraph {
	const g = record( value );
	if ( !Array.isArray( g.points ) || g.points.length < 2 || g.points.length > JUNK_POINT_LIMIT ) {
		throw Error( "Invalid junk market graph" );
	}
	return {
		stock: oneOf( JUNK_STOCKS, g.stock ),
		range: oneOf( JUNK_RANGES, g.range ),
		stepMs: count( g.stepMs ),
		endMs: count( g.endMs ),
		points: g.points.map( count )
	};
}

/*
================
decodeView
================
*/
function decodeView( value: unknown ): JunkView {
	const v = record( value );
	if ( !Array.isArray( v.stocks ) || v.stocks.length > JUNK_STOCKS.length ) {
		throw Error( "Invalid junk market stocks" );
	}
	return {
		feePercent: commerceInteger( v.feePercent, 100 ),
		cutPercent: commerceInteger( v.cutPercent, 100 ),
		growthPercent: commerceInteger( v.growthPercent, 100 ),
		goldBuys: v.goldBuys === true,
		items: count( v.items ),
		value: count( v.value ),
		stocks: v.stocks.map( decodeStock ),
		graph: decodeGraph( v.graph )
	};
}

/*
================
decodeTrade
================
*/
function decodeTrade( value: unknown ): JunkTrade {
	const t = record( value );
	return {
		stock: oneOf( JUNK_STOCKS, t.stock ),
		kind: oneOf( JUNK_KINDS, t.kind ),
		version: count( t.version ),
		gold: count( t.gold ),
		fee: count( t.fee ),
		shares: count( t.shares ),
		items: count( t.items ),
		price: count( t.price )
	};
}

/*
================
createJunkMarket
================
*/
export function createJunkMarket() {
	let view: JunkView | null = null, notice: JunkNotice | null = null;
	let pending: JunkOp | null = null, deadline = 0, sequence = 0;
	// One incident per distinct malformed answer (receiveContained).
	const reportedRejections = new Set<string>();

	const machine = {
		/*
		================
		request

		The frame for one request, or null while a quote or a trade waits for
		its answer: a double click never sends two. A view may be overtaken,
		and its late answer is still a good view.
		================
		*/
		request( request: JunkRequest, now: number ) {
			if ( pending !== null && pending !== "view" && now < deadline ) return null;
			const payload = junkRequestPayload( request );
			pending = request.op;
			deadline = now + JUNK_REQUEST_TIMEOUT_MS;
			return { opcode: JUNK_MARKET_CONTROL, payload };
		},
		/*
		================
		receive

		One answer, decoded whole before anything changes. An answer that names
		no op is the refusal of a loading scene and ends whatever waits.
		================
		*/
		receive( payload: Uint8Array ) {
			if ( payload.length > JUNK_ANSWER_LIMIT ) throw Error( "Junk market answer exceeds limit" );
			const p = record( JSON.parse( new TextDecoder( "utf-8", { fatal: true } ).decode( payload ) ) );
			if ( p.version !== JUNK_ANSWER_VERSION || typeof p.ok !== "boolean" ) {
				throw Error( "Invalid junk market answer" );
			}
			const op = p.op === "" ? pending ?? "view" : oneOf( JUNK_OPS, p.op );
			if ( !p.ok && (typeof p.error !== "string" || p.error.length > JUNK_ERROR_LIMIT) ) {
				throw Error( "Invalid junk market refusal" );
			}
			// A settled trade may come without its view, a view answer never.
			const nextView = p.ok && (op === "view" || p.view !== undefined) ? decodeView( p.view ) : view;
			const trade = p.ok && op !== "view" ? decodeTrade( op === "quote" ? p.quote : p.trade ) : null;
			view = nextView;
			if ( !p.ok || op !== "view" ) {
				notice = { op, ok: p.ok, code: p.ok ? "" : p.error as string, trade, sequence: ++sequence };
			}
			if ( op === pending ) pending = null;
		},
		/*
		================
		receiveContained

		The lane as the session runs it, contained as the consignment
		market's is (market.ts): the lane is port-only and self-delimiting, so
		a malformed answer costs the window its request and never the session.
		The message comes back once each for the lane to report.
		================
		*/
		receiveContained( payload: Uint8Array ): string | null {
			try {
				machine.receive( payload );
				return null;
			} catch ( error ) {
				notice = { op: pending ?? "view", ok: false, code: "unavailable", trade: null, sequence: ++sequence };
				pending = null;
				const message = error instanceof Error ? error.message : String( error );
				if ( reportedRejections.has( message ) || reportedRejections.size >= MAX_RECORDED_DEGRADATIONS ) {
					return null;
				}
				reportedRejections.add( message );
				return message;
			}
		},
		/*
		================
		expire

		A request the server never answered frees the window.
		================
		*/
		expire( now: number ) {
			if ( pending !== null && now >= deadline ) pending = null;
		},
		/*
		================
		reset

		A new world. The notice sequence keeps rising, so the window never
		reads an old one as new.
		================
		*/
		reset() {
			view = null;
			notice = null;
			pending = null;
		},
		/*
		================
		state
		================
		*/
		state(): JunkMarketState {
			return { view, pending, notice };
		}
	};
	return machine;
}

/*
================
junkOrderText

What a quoted order does, for the question the player confirms.
================
*/
export function junkOrderText( order: JunkOrder ): string {
	switch ( order.kind ) {
		case "buy":
			return "Buy shares";
		case "deposit":
			return "Hand in junk";
		case "sell":
			return "Cash out";
	}
}
