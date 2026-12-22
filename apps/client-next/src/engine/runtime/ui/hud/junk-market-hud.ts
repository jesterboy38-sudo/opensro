/*
===========================================================================

junk-market-hud.ts - the junk market window's drafts and its requests

Port-only, custom (SRO_JUNK_MARKET on the server, published to the client at
world entry): the original game has no such market. The window opens from
Gori's talk. This module owns what the player picks and types; the worker
owns what the server said (foundation/gameplay junk-market.ts) and drops a
request while a quote or a trade waits. A trade always takes two steps: the
server's quote opens a question that shows the price and the fee, and only
its Confirm trades, at exactly that quote. junk-market-window.ts draws.

===========================================================================
*/
import type { GameplayCommand, GameplayState } from "@/engine/contracts/gameplay";
import type {
	JunkMarketState,
	JunkNotice,
	JunkOrder,
	JunkRange,
	JunkRequest,
	JunkStockKey,
	JunkTrade
} from "@/engine/contracts/junk-market";
import {
	JUNK_AMOUNT_DIGITS,
	JUNK_RANGES,
	JUNK_STOCKS,
	junkRefusalText
} from "@/engine/foundation/gameplay/junk-market";
import { marketAmount } from "@/engine/foundation/gameplay/market";

// The open window asks for fresh numbers this often: other players trade.
export const JUNK_REFRESH_MS = 5000;
// A picked tab whose first request found the lane busy asks again after this.
const JUNK_RETRY_MS = 500;
// A result or a refusal stays on the status line this long.
export const JUNK_STATUS_MS = 8000;

type SendGameplay = ( command: GameplayCommand ) => void;

/*
================
JunkDialog

The question before a trade: what was asked for and what the server quoted.
================
*/
export interface JunkDialog {
	readonly order: JunkOrder;
	readonly quote: JunkTrade;
}

/*
================
JunkHudState

npc is the Gori the window was opened at. asked is the order whose quote is
on its way. viewAt is when the numbers were last asked for.
================
*/
export interface JunkHudState {
	readonly open: boolean;
	readonly npc: number;
	readonly stock: JunkStockKey;
	readonly range: JunkRange;
	readonly buy: string;
	readonly sell: string;
	readonly asked: JunkOrder | null;
	readonly dialog: JunkDialog | null;
	readonly status: { readonly text: string; readonly ok: boolean; readonly until: number; } | null;
	readonly noticeSeen: number;
	readonly viewAt: number;
}

const CLOSED: JunkHudState = {
	open: false,
	npc: 0,
	stock: "index",
	range: "day",
	buy: "",
	sell: "",
	asked: null,
	dialog: null,
	status: null,
	noticeSeen: 0,
	viewAt: 0
};

/*
================
junkBusy

A quote or a trade waits for its answer; a view never holds a button.
================
*/
export function junkBusy( market: JunkMarketState | undefined ): boolean {
	return market?.pending === "quote" || market?.pending === "trade";
}

/*
================
junkSettledText
================
*/
function junkSettledText( trade: JunkTrade ): string {
	const shares = marketAmount( trade.shares ), gold = marketAmount( trade.gold );
	switch ( trade.kind ) {
		case "buy":
			return `Bought ${shares} shares for ${gold} gold.`;
		case "deposit":
			return `Handed in ${marketAmount( trade.items )} items for ${shares} shares.`;
		case "sell":
			return `Cashed out ${marketAmount( trade.gold - trade.fee )} gold.`;
	}
}

/*
================
createJunkMarketHud
================
*/
export function createJunkMarketHud() {
	let s: JunkHudState = CLOSED;

	/*
	================
	refresh
	================
	*/
	const refresh = ( now: number ): JunkRequest[] => {
		s = { ...s, viewAt: now };
		return [ { op: "view", stock: s.stock, range: s.range } ];
	};

	/*
	================
	quote
	================
	*/
	const quote = ( order: JunkOrder ): JunkRequest[] => {
		s = { ...s, asked: order, dialog: null };
		return [ { op: "quote", npc: s.npc, range: s.range, order } ];
	};

	/*
	================
	say
	================
	*/
	const say = ( text: string, ok: boolean, now: number ) => {
		s = { ...s, status: { text, ok, until: now + JUNK_STATUS_MS } };
	};

	/*
	================
	answered

	A new answer. A quote opens its question; a trade that found the market
	changed asks for a new quote, which the player confirms afresh.
	================
	*/
	const answered = ( notice: JunkNotice, now: number ): JunkRequest[] => {
		const { asked, dialog } = s, trade = notice.trade;
		if ( notice.op === "quote" ) s = { ...s, asked: null };
		if ( !notice.ok || !trade ) {
			say( junkRefusalText( notice.code ), false, now );
			if ( notice.op !== "trade" ) return [];
			s = { ...s, dialog: null };
			return notice.code === "moved" && dialog ? quote( dialog.order ) : refresh( now );
		}
		if ( notice.op === "trade" ) {
			s = { ...s, dialog: null, buy: "", sell: "" };
			say( junkSettledText( trade ), true, now );
			return [];
		}
		if ( asked && asked.kind === trade.kind && asked.stock === trade.stock ) {
			s = { ...s, dialog: { order: asked, quote: trade } };
		}
		return [];
	};

	/*
	================
	held

	The account's shares of the open tab.
	================
	*/
	const held = ( game: GameplayState ): number =>
		game.junk?.view?.stocks.find( row => row.key === s.stock )?.shares ?? 0;

	/*
	================
	order

	The order a trade button asks a quote for, or null for a field that holds
	no amount. The index has no such field to sell: it sells every share.
	================
	*/
	const order = ( id: string, game: GameplayState ): JunkOrder | null => {
		if ( id === "junk-deposit" ) return { kind: "deposit", stock: s.stock, amount: 0 };
		const all = id === "junk-sell" && s.stock === "index";
		const amount = all ? held( game ) : Number( id === "junk-buy" ? s.buy : s.sell );
		return amount > 0 ? { kind: id === "junk-buy" ? "buy" : "sell", stock: s.stock, amount } : null;
	};

	/*
	================
	pick

	A click on a tab, a range or a Max, or null for any other control.
	================
	*/
	const pick = ( id: string, game: GameplayState, now: number ): JunkRequest[] | null => {
		const stock = JUNK_STOCKS.find( key => id === "junk-stock:" + key );
		if ( stock ) {
			s = { ...s, stock, buy: "", sell: "" };
			return refresh( now );
		}
		const range = JUNK_RANGES.find( name => id === "junk-range:" + name );
		if ( range ) {
			s = { ...s, range };
			return refresh( now );
		}
		if ( id === "junk-buy-max" ) {
			hud.edit( "junk-buy-amount", String( game.progression?.gold ?? 0 ) );
			return [];
		}
		if ( id === "junk-sell-max" ) {
			hud.edit( "junk-sell-amount", String( held( game ) ) );
			return [];
		}
		return null;
	};

	/*
	================
	send
	================
	*/
	const send = ( requests: readonly JunkRequest[], sendGameplay: SendGameplay ) => {
		for ( const request of requests ) sendGameplay( { kind: "junk-market", request } );
	};

	const hud = {
		/*
		================
		click

		activate, sent. Opening the window ends the talk with Gori as the
		market's does (ui.ts activateMarket). False for another window's click.
		================
		*/
		click( id: string, game: GameplayState | null | undefined, now: number, sendGameplay: SendGameplay ): boolean {
			const requests = hud.activate( id, game, now );
			if ( !requests ) return false;
			if ( id === "junk-open" && game?.npcConversation ) sendGameplay( { kind: "npc-close" } );
			send( requests, sendGameplay );
			return true;
		},
		/*
		================
		step

		observe, sent. True when the window must be drawn again.
		================
		*/
		step(
			game: GameplayState | null | undefined,
			inWorld: boolean,
			now: number,
			sendGameplay: SendGameplay
		): boolean {
			const before = s;
			send( hud.observe( game, inWorld, now ), sendGameplay );
			return s !== before;
		},
		/*
		================
		isOpen
		================
		*/
		isOpen(): boolean {
			return s.open;
		},
		/*
		================
		state
		================
		*/
		state(): JunkHudState {
			return s;
		},
		/*
		================
		edit

		One typed amount, kept to digits. False for a field of another window.
		================
		*/
		edit( id: string, value: string ): boolean {
			if ( !s.open || s.dialog ) return false;
			const digits = value.replace( /[^0-9]/g, "" ).replace( /^0+/, "" ).slice( 0, JUNK_AMOUNT_DIGITS );
			if ( id === "junk-buy-amount" ) s = { ...s, buy: digits };
			else if ( id === "junk-sell-amount" ) s = { ...s, sell: digits };
			else return false;
			return true;
		},
		/*
		================
		escape

		Escape closes the question, then the window. False when closed.
		================
		*/
		escape(): boolean {
			if ( !s.open ) return false;
			s = s.dialog ? { ...s, dialog: null } : { ...CLOSED, noticeSeen: s.noticeSeen };
			return true;
		},
		/*
		================
		activate

		One click: the requests to send, or null for a control this window does
		not own. The question is modal: only its two buttons and the close box
		answer while it is up.
		================
		*/
		activate( id: string, game: GameplayState | null | undefined, now: number ): readonly JunkRequest[] | null {
			if ( !game || !id.startsWith( "junk-" ) ) return null;
			if ( id === "junk-open" ) {
				if ( !game.junkMarket || !game.target ) return [];
				s = { ...CLOSED, open: true, npc: game.target, noticeSeen: game.junk?.notice?.sequence ?? 0 };
				return refresh( now );
			}
			if ( !s.open ) return null;
			if ( id === "junk-close" ) {
				s = { ...CLOSED, noticeSeen: s.noticeSeen };
				return [];
			}
			const dialog = s.dialog;
			if ( dialog ) {
				if ( id === "junk-cancel" ) s = { ...s, dialog: null };
				if ( id !== "junk-confirm" || junkBusy( game.junk ) ) return [];
				return [ {
					op: "trade",
					npc: s.npc,
					range: s.range,
					order: dialog.order,
					version: dialog.quote.version,
					expect: dialog.quote.gold
				} ];
			}
			const picked = pick( id, game, now );
			if ( picked ) return picked;
			if ( id !== "junk-buy" && id !== "junk-sell" && id !== "junk-deposit" ) return [];
			const wanted = junkBusy( game.junk ) ? null : order( id, game );
			return wanted ? quote( wanted ) : [];
		},
		/*
		================
		observe

		Each frame: closes with the world, takes a new answer and keeps the
		numbers fresh. Returns the requests to send.
		================
		*/
		observe( game: GameplayState | null | undefined, inWorld: boolean, now: number ): readonly JunkRequest[] {
			if ( !s.open ) return [];
			if ( !inWorld || !game?.junkMarket ) {
				s = { ...CLOSED, noticeSeen: s.noticeSeen };
				return [];
			}
			const market = game.junk, notice = market?.notice;
			if ( s.status && now >= s.status.until ) s = { ...s, status: null };
			if ( notice && notice.sequence > s.noticeSeen ) {
				s = { ...s, noticeSeen: notice.sequence };
				return answered( notice, now );
			}
			if ( !market || market.pending !== null ) return [];
			const graph = market.view?.graph, stale = graph?.stock !== s.stock || graph.range !== s.range;
			return now - s.viewAt >= (stale ? JUNK_RETRY_MS : JUNK_REFRESH_MS) ? refresh( now ) : [];
		}
	};
	return hud;
}
