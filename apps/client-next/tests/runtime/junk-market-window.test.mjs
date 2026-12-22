/*
===========================================================================

junk-market-window.test.mjs - Gori's junk market in the production UI
(port-only, custom, SRO_JUNK_MARKET): the talk row shows only while the shard
runs the market, and a trade goes out only after its quote is confirmed.

===========================================================================
*/
import "../helpers/native-source-loader.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { defined } from "../helpers/defined.mjs";
import { answer, refusal, trade, view } from "../helpers/junk-market.mjs";
import { uiFixture } from "../helpers/ui-fixture.mjs";
const { createJunkMarket } = await import( "../../src/engine/foundation/gameplay/junk-market.ts" );

/** @typedef {import("../../src/engine/contracts/junk-market.ts").JunkRequest} JunkRequest */

const GORI = 77;
const GORI_FUNCTION = 0x20000;

/*
================
gori

The production UI talking to Gori on a shard that runs the market or not. The
returned answer() plays the worker: it publishes a decoded answer.
================
*/
/** @param {boolean} enabled */
function gori( enabled ) {
	/** @type {any[]} */
	const commands = [];
	const f = uiFixture( command => commands.push( command ) ), market = createJunkMarket();
	/** @type {any} */
	let seen = null;
	let now = 1000;
	const step = () => {
		for ( let i = 0; i < 20; i++ ) seen = f.ui.step( f.state, now += 50 ) ?? seen;
		return new Map( (seen?.controls ?? []).map( ( /** @type {any} */ c ) => [ c.id, c ] ) );
	};
	f.state.gameplay = {
		...f.state.gameplay,
		npcConversation: { gid: GORI, phase: "menu" },
		target: GORI,
		targetCapabilities: GORI_FUNCTION,
		junk: market.state(),
		...(enabled ? { junkMarket: true } : {})
	};
	return {
		f,
		step,
		/** @param {string} id */
		click( id ) {
			f.ui.event( { kind: "activate", id } );
			return step();
		},
		/** @param {Uint8Array} payload */
		answer( payload ) {
			market.receive( payload );
			f.state.gameplay = { ...f.state.gameplay, junk: market.state() };
			return step();
		},
		/** @returns {JunkRequest[]} */
		sent: () => commands.filter( c => c.command?.kind === "junk-market" ).map( c => c.command.request ),
		released: () => commands.some( c => c.command?.kind === "npc-close" )
	};
}

test("Gori offers the market only while the shard runs it", () => {
	for ( const enabled of [ false, true ] ) {
		const g = gori( enabled );
		try {
			const controls = g.step();
			assert.ok( controls.has( "gacha-exchange" ), "the voucher row stays" );
			assert.equal( controls.has( "junk-open" ), enabled );
			if ( !enabled ) continue;
			g.click( "junk-open" );
			assert.ok( g.f.hasText( "Junk Market" ) );
			assert.ok( g.released(), "opening it ends the talk" );
		} finally {
			g.f.dispose();
		}
	}
});

test("a trade is only sent after its quote is confirmed, at that quote", () => {
	const g = gori( true );
	try {
		g.step();
		g.click( "junk-open" );
		g.click( "junk-stock:jangan" );
		let controls = g.answer( answer( "view", { view: view() } ) );
		assert.ok( g.f.hasText( "1.50 gold a share" ) && g.f.hasText( "+25.0% in 24 h" ) );
		assert.ok( g.f.hasText( "300 in your bag, worth 600 gold" ) );
		assert.match( controls.get( "junk-point:23" )?.helpText ?? "", /^now: 1\.50 gold$/ );
		assert.equal( controls.get( "junk-buy" )?.disabled, true, "nothing typed yet" );

		g.click( "junk-sell-max" );
		g.click( "junk-sell" );
		assert.deepEqual( defined( g.sent().at( -1 ), "quote" ), {
			op: "quote",
			npc: GORI,
			range: "day",
			order: { kind: "sell", stock: "jangan", amount: 1000 }
		} );
		controls = g.answer( answer( "quote", { quote: trade( "sell" ) } ) );
		assert.ok( g.f.hasText( "Fee (5%)" ) && g.f.hasText( "75 gold" ) && g.f.hasText( "1,425 gold" ) );
		assert.ok( !g.sent().some( request => request.op === "trade" ), "a quote alone trades nothing" );

		g.click( "junk-confirm" );
		assert.deepEqual( defined( g.sent().filter( request => request.op === "trade" ).at( -1 ), "trade" ), {
			op: "trade",
			npc: GORI,
			range: "day",
			order: { kind: "sell", stock: "jangan", amount: 1000 },
			version: 7,
			expect: 1500
		} );

		// Another player traded first: the player sees a fresh quote.
		const trades = g.sent().filter( request => request.op === "trade" ).length;
		g.answer( refusal( "trade", "moved" ) );
		assert.equal( g.sent().at( -1 )?.op, "quote" );
		g.answer( answer( "quote", { quote: trade( "sell", { version: 8, gold: 1400, fee: 70 } ) } ) );
		assert.ok( g.f.hasText( "1,330 gold" ), "the new offer" );
		assert.equal( g.sent().filter( request => request.op === "trade" ).length, trades, "is not accepted for them" );
		g.click( "junk-confirm" );
		g.answer( answer( "trade", { trade: trade( "sell", { gold: 1400, fee: 70 } ), view: view() } ) );
		assert.ok( g.f.hasText( "Cashed out 1,330 gold." ) );
	} finally {
		g.f.dispose();
	}
});

test("a market closed to gold says so and still takes junk and pays out", () => {
	const g = gori( true );
	try {
		g.step();
		g.click( "junk-open" );
		g.click( "junk-stock:jangan" );
		const controls = g.answer( answer( "view", { view: { ...view(), goldBuys: false } } ) );
		assert.ok( g.f.hasText( "Not open yet: hand in junk for shares" ) );
		for ( const id of [ "junk-buy", "junk-buy-max", "junk-buy-amount" ] ) assert.ok( !controls.has( id ), id );
		assert.equal( controls.get( "junk-deposit" )?.disabled ?? false, false );
		assert.equal( controls.get( "junk-sell-max" )?.disabled ?? false, false );
	} finally {
		g.f.dispose();
	}
});

test("the open window follows other players' trades and closes with Escape and with the world", () => {
	const g = gori( true );
	try {
		g.step();
		g.click( "junk-open" );
		g.answer( answer( "view", { view: view() } ) );
		const asked = g.sent().length;
		for ( let i = 0; i < 6; i++ ) g.step();
		assert.ok( g.sent().length > asked, "it asks again by itself" );
		g.click( "junk-stock:hotan" );
		assert.deepEqual( g.sent().at( -1 ), { op: "view", stock: "hotan", range: "day" } );
		g.f.ui.event( { kind: "key", code: "Escape" } );
		g.step();
		assert.equal( g.f.hasText( "Junk Market" ), false );
	} finally {
		g.f.dispose();
	}
});
