/*
===========================================================================

junk-market.test.mjs - Gori's junk market in the client (port-only, custom,
SRO_JUNK_MARKET): the wire is decoded whole or not at all, gold or junk only moves after the player has
confirmed the server's own quote, and the graph is drawn from its points.

===========================================================================
*/
import "../helpers/native-source-loader.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { defined } from "../helpers/defined.mjs";
import { answer, decode, encode, refusal, stock, trade, view } from "../helpers/junk-market.mjs";
const { createJunkMarket, junkChangeText, junkPriceText, junkRequestPayload } = await import(
	"../../src/engine/foundation/gameplay/junk-market.ts"
);
const { createJunkMarketHud, JUNK_REFRESH_MS } = await import(
	"../../src/engine/runtime/ui/hud/junk-market-hud.ts"
);
const { drawJunkMarketWindow } = await import( "../../src/engine/runtime/ui/hud/junk-market-window.ts" );

/** @typedef {import("../../src/engine/contracts/junk-market.ts").JunkOrder} JunkOrder */

const GORI = 77;

test("one quote or trade waits at a time, and a view never holds it up", () => {
	const market = createJunkMarket();
	/** @type {JunkOrder} */
	const order = { kind: "buy", stock: "jangan", amount: 1500 };
	const sent = defined( market.request( { op: "view", stock: "jangan", range: "day" }, 0 ), "view" );
	assert.equal( sent.opcode, 23 );
	const quote = defined( market.request( { op: "quote", npc: GORI, range: "day", order }, 1 ), "quote" );
	assert.deepEqual( decode( quote.payload ), {
		op: "quote",
		npc: GORI,
		stock: "jangan",
		range: "day",
		kind: "buy",
		amount: 1500
	} );
	assert.equal( market.request( { op: "quote", npc: GORI, range: "day", order }, 2 ), null, "a double click" );
	market.receive( answer( "view", { view: view() } ) );
	assert.equal( market.state().pending, "quote", "the late view is taken and the quote still waits" );
	assert.equal( market.state().view?.stocks.length, 6 );
	market.receive( answer( "quote", { quote: trade( "buy" ) } ) );
	assert.equal( market.state().pending, null );
	assert.equal( market.state().notice?.trade?.shares, 990 );
});

test("a malformed answer costs the window its request and nothing else", () => {
	const market = createJunkMarket();
	market.receive( answer( "view", { view: view() } ) );
	const shown = market.state().view;
	assert.ok( market.receiveContained( encode( {} ) ), "the first is reported" );
	assert.equal( market.receiveContained( encode( {} ) ), null, "and only once" );
	for (
		const bad of [
			answer( "view", {} ),
			answer( "view", { view: { ...view(), stocks: [ stock( "silk" ) ] } } ),
			answer( "quote", { quote: trade( "buy", { gold: -1 } ) } ),
			answer( "short", {} ),
			encode( { version: 1, op: "view", ok: true, view: view() } ),
			new Uint8Array( [ 0xff ] )
		]
	) {
		market.request( { op: "view", stock: "jangan", range: "day" }, 0 );
		market.receiveContained( bad );
		assert.equal( market.state().view, shown );
		assert.equal( market.state().pending, null );
		assert.equal( market.state().notice?.code, "unavailable" );
	}
});

test("an amount the server would refuse is never sent", () => {
	for ( const amount of [ 0, -5, 1.5, Number.NaN, 2e15 ] ) {
		assert.throws( () =>
			junkRequestPayload( {
				op: "quote",
				npc: GORI,
				range: "day",
				order: { kind: "buy", stock: "jangan", amount }
			} )
		);
	}
});

test("prices and changes read as the window prints them", () => {
	assert.equal( junkPriceText( 123456789 ), "1,234,567.89" );
	assert.equal( junkPriceText( 5 ), "0.05" );
	assert.equal( junkChangeText( 120, 150 ), "+25.0%" );
	assert.equal( junkChangeText( 200, 150 ), "-25.0%" );
});

// ============================================================================

/*
================
desk

The window's owner and the worker's, joined without the rest of the UI.
================
*/
function desk() {
	const market = createJunkMarket(), hud = createJunkMarketHud();
	const game =
		() => /** @type {import("../../src/engine/contracts/gameplay.ts").GameplayState} */ (/** @type {unknown} */ ({
			junkMarket: true,
			target: GORI,
			progression: { gold: 5000 },
			junk: market.state()
		}));
	let now = 0;
	/** @param {readonly import("../../src/engine/contracts/junk-market.ts").JunkRequest[] | null} requests */
	const send = requests => {
		for ( const request of requests ?? [] ) market.request( request, now );
		return requests ?? [];
	};
	return {
		hud,
		game,
		/** @param {string} id */
		click: id => send( hud.activate( id, game(), now ) ),
		/** @param {Uint8Array} payload */
		answer( payload ) {
			market.receive( payload );
			return send( hud.observe( game(), true, now ) );
		},
		/** @param {number} ms */
		wait( ms ) {
			now += ms;
			return send( hud.observe( game(), true, now ) );
		}
	};
}

/*
================
draw

The window drawn into lists: its texts, rects and controls.
================
*/
/** @param {ReturnType<typeof desk>} d */
function draw( d ) {
	/** @type {string[]} */
	const texts = [];
	/** @type {{ r: readonly number[], color: readonly number[] }[]} */
	const rects = [];
	/** @type {any} */
	const frame = {
		w: 1280,
		h: 720,
		white: [ 1, 1, 1, 1 ],
		quads: [],
		controls: [],
		text: {
			run: ( /** @type {string} */ value ) => ({ width: value.length * 6 }),
			quads( /** @type {string} */ value ) {
				texts.push( value );
				return [];
			}
		}
	};
	/** @type {any} */
	const paint = {
		beginWindow: () => [ 0, 0, 0, 0 ],
		endWindow() {},
		windowOrigin: ( /** @type {any} */ _, /** @type {any} */ spec ) => spec.initial,
		windowBox() {},
		closeButton() {},
		button: ( /** @type {any} */ _, /** @type {any} */ spec ) => frame.controls.push( spec ),
		rect: ( /** @type {any} */ _, /** @type {any} */ spec ) => rects.push( spec )
	};
	drawJunkMarketWindow( frame, paint, { hud: d.hud.state(), game: d.game(), focus: null, caretVisible: false } );
	return {
		texts,
		rects,
		/** @param {string} id */
		control: id => frame.controls.find( ( /** @type {any} */ c ) => c.id === id )
	};
}

test("a trade is only sent after its quote is confirmed, and a moved market asks again", () => {
	const d = desk();
	assert.deepEqual( d.click( "junk-open" ), [ { op: "view", stock: "index", range: "day" } ] );
	assert.deepEqual( d.click( "junk-stock:jangan" ), [ { op: "view", stock: "jangan", range: "day" } ] );
	d.answer( answer( "view", { view: view() } ) );
	assert.equal( draw( d ).control( "junk-buy" ).disabled, true, "nothing typed yet" );
	d.click( "junk-buy-max" );
	/** @type {JunkOrder} */
	const order = { kind: "buy", stock: "jangan", amount: 5000 };
	assert.deepEqual( d.click( "junk-buy" ), [ { op: "quote", npc: GORI, range: "day", order } ] );
	assert.deepEqual( d.answer( answer( "quote", { quote: trade( "buy" ) } ) ), [], "a quote alone trades nothing" );
	assert.deepEqual( d.click( "junk-deposit" ), [], "the question is modal" );
	const confirmed = { op: "trade", npc: GORI, range: "day", order, version: 7, expect: 1500 };
	assert.deepEqual( d.click( "junk-confirm" ), [ confirmed ] );
	assert.deepEqual( d.click( "junk-confirm" ), [], "a second click waits" );

	assert.deepEqual( d.answer( refusal( "trade", "moved" ) ), [ { op: "quote", npc: GORI, range: "day", order } ] );
	d.answer( answer( "quote", { quote: trade( "buy", { version: 8, shares: 900 } ) } ) );
	assert.ok( draw( d ).texts.includes( "900 shares" ), "the new offer waits for its own Confirm" );
	d.click( "junk-cancel" );
	assert.equal( d.hud.state().dialog, null );
});

test("a quote for a question the player left behind opens nothing", () => {
	const d = desk();
	d.click( "junk-open" );
	d.answer( answer( "view", { view: view() } ) );
	d.click( "junk-deposit" );
	d.click( "junk-close" );
	d.click( "junk-open" );
	d.answer( answer( "quote", { quote: trade( "deposit" ) } ) );
	assert.equal( d.hud.state().dialog, null );
});

test("the open window keeps its numbers fresh and closes with the world", () => {
	const d = desk();
	d.click( "junk-open" );
	d.answer( answer( "view", { view: view( "index" ) } ) );
	assert.deepEqual( d.wait( JUNK_REFRESH_MS - 1 ), [] );
	assert.equal( d.wait( 1 ).length, 1 );
	d.answer( answer( "view", { view: view( "index" ) } ) );
	assert.deepEqual( d.click( "junk-range:week" ), [ { op: "view", stock: "index", range: "week" } ] );
	d.hud.observe( d.game(), false, 0 );
	assert.equal( d.hud.isOpen(), false );
});

test("the graph spans its panel, highest price on top, and says each time's price", () => {
	const d = desk();
	d.click( "junk-open" );
	d.click( "junk-stock:jangan" );
	d.answer( answer( "view", { view: view() } ) );
	const drawn = draw( d ), steps = drawn.rects.filter( rect => rect.r[3] === 2 && rect.color[3] === 1 );
	const [flat, high, end] = steps.map( rect => rect.r );
	assert.equal( steps.length, 3, "equal neighbours share one step" );
	assert.ok( defined( high )[1] < defined( end )[1] && defined( end )[1] < defined( flat )[1] );
	assert.equal( defined( flat )[0] + defined( flat )[2], defined( high )[0], "no gap between steps" );
	assert.ok( drawn.texts.includes( "1.50 gold a share" ) && drawn.texts.includes( "+25.0% in 24 h" ) );
	assert.equal( drawn.control( "junk-point:23" ).helpText, "now: 1.50 gold" );

	d.answer( answer( "view", { view: { ...view(), graph: { ...view().graph, points: [ 0, 0 ] } } } ) );
	assert.ok( draw( d ).rects.every( rect => rect.r.every( Number.isFinite ) ), "a flat graph still draws" );
});

test("the central market lists the towns, and trades all of them at once", () => {
	const d = desk();
	d.click( "junk-open" );
	const towns = view( "index" ).stocks.map( ( row, i ) =>
		row.key === "index" ? { ...row, shares: 5000 } : { ...row, price: 200 + i, worth: 10 + i }
	);
	d.answer( answer( "view", { view: { ...view( "index" ), stocks: towns } } ) );
	const drawn = draw( d );
	for ( const text of [ "1.50 gold on average", "Hotan", "2.02", "+68.3%", "12" ] ) {
		assert.ok( drawn.texts.includes( text ), text );
	}
	assert.equal( drawn.control( "junk-sell-amount" ), undefined, "there is no number to type" );
	assert.deepEqual( d.click( "junk-sell" ), [
		{ op: "quote", npc: GORI, range: "day", order: { kind: "sell", stock: "index", amount: 5000 } }
	] );
	d.answer( refusal( "quote", "shares" ) );
	assert.deepEqual( d.click( "junk-deposit" ), [
		{ op: "quote", npc: GORI, range: "day", order: { kind: "deposit", stock: "index", amount: 0 } }
	] );
});
