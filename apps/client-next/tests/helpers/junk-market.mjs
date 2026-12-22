/*
===========================================================================

junk-market.mjs - answers of the junk market's server lane, for its tests

Port-only, custom (SRO_JUNK_MARKET): the shapes action/junkmarket.go sends.

===========================================================================
*/

/** @typedef {import("../../src/engine/contracts/junk-market.ts").JunkTradeKind} JunkTradeKind */

/** @param {unknown} value */
export const encode = value => new TextEncoder().encode( JSON.stringify( value ) );
/** @param {Uint8Array} bytes */
export const decode = bytes => JSON.parse( new TextDecoder().decode( bytes ) );
/** @param {string} key */
export const stock = key => ({
	key,
	price: 150,
	before: 120,
	pot: 9_000_000,
	volume: 500_000,
	shares: 1000,
	cost: 1200,
	worth: 1400,
	items: 300,
	value: 600
});
/** @param {string} [key] @param {string} [range] */
export const view = ( key = "arrows", range = "day" ) => ({
	feePercent: 5,
	goldBuys: true,
	stocks: [ stock( "arrows" ), stock( "bolts" ), stock( "stones" ) ],
	graph: { stock: key, range, stepMs: 900000, endMs: 1_000_000_000, points: [ 120, 120, 180, 150 ] }
});
/** @param {JunkTradeKind} kind @param {Record<string, unknown>} [extra] */
export const trade = ( kind, extra = {} ) => ({
	stock: "arrows",
	kind,
	version: 7,
	gold: 1500,
	fee: kind === "sell" ? 75 : 0,
	shares: 990,
	items: kind === "deposit" ? 300 : 0,
	price: 151,
	...extra
});
/** @param {string} op @param {Record<string, unknown>} body */
export const answer = ( op, body ) => encode( { version: 1, op, ok: true, ...body } );
/** @param {string} op @param {string} error */
export const refusal = ( op, error ) => encode( { version: 1, op, ok: false, error } );
