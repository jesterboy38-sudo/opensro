/*
===========================================================================

junk-market-window.ts - the junk market window, drawn

Port-only, custom (SRO_JUNK_MARKET): the original game has no such market, so
the window has no authored layout. It is built from the client's own chrome,
as the consignment market's is:

	top     a tab for the central market and one for each town
	left    the price and its change over a day beside the central market's,
	        the price graph for a day or a week, the gold in the stock, the
	        gold traded and the shop earnings to come; the central market
	        lists the towns under a lower graph
	right   the account's shares with what they would pay out now and the
	        profit; handing in junk, buying with gold when the server
	        has it open, cashing out

A quote opens a question over the window that shows the price and the fee.
Every number is the server's; junk-market-hud.ts holds the drafts.

===========================================================================
*/
import type { GameplayState } from "@/engine/contracts/gameplay";
import type { JunkGraph, JunkStockKey, JunkStockView, JunkView } from "@/engine/contracts/junk-market";
import type { UiQuad, UiRect } from "@/engine/contracts/ui";
import { nativeImage } from "@/engine/foundation/assets/native-image-path";
import {
	JUNK_AMOUNT_DIGITS,
	JUNK_RANGES,
	JUNK_STOCKS,
	junkChangeText,
	junkOrderText,
	junkPriceText
} from "@/engine/foundation/gameplay/junk-market";
import { marketAmount } from "@/engine/foundation/gameplay/market";
import type { UiAuthoredFrame } from "../frame/frame-contract";
import { junkBusy, type JunkDialog, type JunkHudState } from "./junk-market-hud";
import {
	BUTTON_HEIGHT,
	DIM,
	GOLD,
	IFCOMMON,
	LINE,
	MARGIN,
	type MarketPaint,
	OK,
	REFUSED,
	type WindowFocus,
	windowPenOf
} from "./market-window-pen";

const WINDOW_WIDTH = 720;
const WINDOW_HEIGHT = 474;
const WINDOW_TILE = nativeImage( IFCOMMON + "bg_tile/com_bg_tile_d.ddj" );
const TAB_TOP = 40;
const TAB_GAP = 4;
const TAB_PITCH = (WINDOW_WIDTH - 2 * MARGIN + TAB_GAP) / JUNK_STOCKS.length;
const TAB_WIDTH = TAB_PITCH - TAB_GAP;
const BODY_TOP = 74;
// The left column: the price line, the graph and the totals.
const CHART_WIDTH = 450;
const PRICE_HEIGHT = 28;
const RANGE_WIDTH = 56;
const CHART_TOP = BODY_TOP + PRICE_HEIGHT + 4;
const CHART_HEIGHT = 262;
const TOTALS_TOP = CHART_TOP + CHART_HEIGHT + 6;
// The central market's list of towns, taken off its graph's height.
const TOWN_HEIGHT = 18;
const TOWNS_HEIGHT = (JUNK_STOCKS.length) * TOWN_HEIGHT + 6;
// The list's columns: the right edges of the price, the change and the worth.
const TOWN_COLUMNS = [ 200, 300, CHART_WIDTH - 8 ] as const;
// The graph inside its panel: the prices on the left, the times below.
const PRICE_GUTTER = 66;
const TIME_GUTTER = 22;
const PLOT_INSET = 12;
const LINE_WIDTH = 2;
// The hover help covers the graph in this many upright bands.
const HOVER_BANDS = 24;
// A flat graph still spans this part of its price, so its line sits mid-way.
const FLAT_SPAN = .1;
const HOUR_MS = 3_600_000;
const HOURS_PER_DAY = 24;
// The right column and its rows.
const SIDE_LEFT = MARGIN + CHART_WIDTH + 10;
const SIDE_WIDTH = WINDOW_WIDTH - SIDE_LEFT - MARGIN;
const ROW_HEIGHT = 20;
const SHARES_HEIGHT = 112;
const SECTION_GAP = 8;
const MAX_WIDTH = 44;
const DEPOSIT_HEIGHT = 78;
const AMOUNT_HEIGHT = 74;
const STATUS_HEIGHT = 24;
// The question.
const DIALOG_WIDTH = 340;
const DIALOG_HEIGHT = 176;
const DIALOG_BUTTON = 110;
const DIALOG_FILL: UiQuad["color"] = [ .03, .035, .03, 1 ];
// The area under the line: the same gold, faint.
const AREA: UiQuad["color"] = [ GOLD[0], GOLD[1], GOLD[2], .12 ];

const STOCK_NAMES: Readonly<Record<JunkStockKey, string>> = {
	index: "Central market",
	jangan: "Jangan",
	donwhang: "Donwhang",
	hotan: "Hotan",
	samarkand: "Samarkand",
	constantinople: "Constantinople"
};
const RANGE_NAMES = { day: "Day", week: "Week" } as const;

/*
================
JunkPaint
================
*/
export type JunkPaint =
	& Pick<MarketPaint, "beginWindow" | "endWindow" | "windowOrigin" | "windowBox" | "rect" | "button">
	& {
		closeButton( frame: UiAuthoredFrame, x: number, y: number, id: "junk-close" ): void;
	};

/*
================
JunkWindowView
================
*/
export interface JunkWindowView extends WindowFocus {
	readonly hud: JunkHudState;
	readonly game: GameplayState;
}

/*
================
JunkPen
================
*/
interface JunkPen extends ReturnType<typeof windowPenOf> {
	readonly frame: UiAuthoredFrame;
	readonly paint: JunkPaint;
	readonly view: JunkWindowView;
	readonly px: number;
	readonly py: number;
}

/*
================
drawJunkMarketWindow
================
*/
export function drawJunkMarketWindow( frame: UiAuthoredFrame, paint: JunkPaint, view: JunkWindowView ) {
	const admission = paint.beginWindow( frame );
	const [px, py] = paint.windowOrigin( frame, {
		name: "JunkMarket",
		initial: [
			Math.max( 0, (frame.w - WINDOW_WIDTH) / 2 ),
			Math.max( 0, (frame.h - WINDOW_HEIGHT) / 3 ),
			WINDOW_WIDTH,
			WINDOW_HEIGHT
		],
		id: "window-drag:JunkMarket"
	} );
	paint.windowBox( frame, {
		title: "Junk Market",
		x: px,
		y: py,
		width: WINDOW_WIDTH,
		height: WINDOW_HEIGHT,
		tile: WINDOW_TILE
	} );
	paint.closeButton( frame, px + WINDOW_WIDTH - 26, py + 10, "junk-close" );
	const pen: JunkPen = { ...windowPenOf( frame, paint, view ), frame, paint, view, px, py };
	JUNK_STOCKS.forEach( ( key, i ) => {
		pen.button(
			"junk-stock:" + key,
			STOCK_NAMES[key],
			px + MARGIN + i * TAB_PITCH,
			py + TAB_TOP,
			TAB_WIDTH,
			false,
			view.hud.stock === key
		);
	} );
	const stock = view.game.junk?.view?.stocks.find( row => row.key === view.hud.stock );
	if ( stock && view.game.junk?.view ) {
		priceColumn( pen, stock, view.game.junk.view );
		tradeColumn( pen, stock, view.game.junk.view );
	} else {
		pen.text(
			"Asking Gori for the prices...",
			[ px, py + BODY_TOP, WINDOW_WIDTH, CHART_HEIGHT ],
			DIM,
			1
		);
	}
	const status = view.hud.status;
	if ( status ) {
		pen.text(
			status.text,
			[ px + MARGIN, py + WINDOW_HEIGHT - STATUS_HEIGHT - 8, WINDOW_WIDTH - 2 * MARGIN, STATUS_HEIGHT ],
			status.ok ? OK : REFUSED,
			1
		);
	}
	if ( view.hud.dialog ) question( pen, view.hud.dialog, view.game.junk?.view?.feePercent ?? 0 );
	paint.endWindow( frame, admission, "junk-market" );
}

// ============================================================================

/*
================
line

One caption and its value on the two ends of a row.
================
*/
function line( pen: JunkPen, r: UiRect, caption: string, value: string, color: UiQuad["color"] = pen.frame.white ) {
	pen.text( caption, r, DIM );
	pen.text( value, r, color, 2 );
}

/*
================
priceColumn
================
*/
function priceColumn( pen: JunkPen, stock: JunkStockView, market: JunkView ) {
	const { px, py, view } = pen, left = px + MARGIN, top = py + BODY_TOP, central = stock.key === "index";
	const price = `${junkPriceText( stock.price )} gold ${central ? "on average" : "a share"}`;
	const priceWidth = pen.frame.text.run( price ).width;
	pen.text( price, [ left, top, priceWidth + 2, PRICE_HEIGHT ], GOLD );
	const change = `${junkChangeText( stock.before, stock.price )} in 24 h`, changeLeft = left + priceWidth + 14;
	pen.text( change, [ changeLeft, top, CHART_WIDTH / 2, PRICE_HEIGHT ], changeColor( stock ) );
	const index = market.stocks.find( row => row.key === "index" );
	if ( index && !central ) {
		pen.text(
			`(market ${junkChangeText( index.before, index.price )})`,
			[ changeLeft + pen.frame.text.run( change ).width + 8, top, CHART_WIDTH / 2, PRICE_HEIGHT ],
			DIM
		);
	}
	JUNK_RANGES.forEach( ( range, i ) => {
		pen.button(
			"junk-range:" + range,
			RANGE_NAMES[range],
			left + CHART_WIDTH - (JUNK_RANGES.length - i) * (RANGE_WIDTH + 4) + 4,
			top,
			RANGE_WIDTH,
			false,
			view.hud.range === range
		);
	} );
	const height = central ? CHART_HEIGHT - TOWNS_HEIGHT : CHART_HEIGHT;
	const panel: UiRect = [ left, py + CHART_TOP, CHART_WIDTH, height ];
	pen.panel( panel );
	const graph = market.graph;
	if ( graph.stock === stock.key && graph.range === view.hud.range ) priceGraph( pen, panel, graph );
	if ( central ) townList( pen, left, py + CHART_TOP + height + 6, market.stocks );
	const half = (CHART_WIDTH - 20) / 2, totals = py + TOTALS_TOP;
	line(
		pen,
		[ left, totals, half, ROW_HEIGHT ],
		central ? "Gold in all stocks" : "Gold in the stock",
		marketAmount( stock.pot ),
		GOLD
	);
	line(
		pen,
		[ left + half + 20, totals, half, ROW_HEIGHT ],
		"Traded in 24 hours",
		marketAmount( stock.volume ),
		GOLD
	);
	const shops = central ? "every town's shops" : `${STOCK_NAMES[stock.key]}'s shops`;
	line(
		pen,
		[ left, totals + ROW_HEIGHT, CHART_WIDTH, ROW_HEIGHT ],
		`${market.cutPercent}% of gold spent in ${shops}, still to be paid in`,
		marketAmount( stock.coming ),
		GOLD
	);
}

/*
================
changeColor
================
*/
function changeColor( stock: JunkStockView ): UiQuad["color"] {
	return stock.price === stock.before ? DIM : stock.price > stock.before ? OK : REFUSED;
}

/*
================
townList

The towns against each other: price, change over a day, and what the
account's shares would pay out.
================
*/
function townList( pen: JunkPen, left: number, top: number, stocks: readonly JunkStockView[] ) {
	const row = ( i: number, name: string, values: readonly string[], colors: readonly UiQuad["color"][] ) => {
		const y = top + i * TOWN_HEIGHT;
		pen.text( name, [ left + 8, y, TOWN_COLUMNS[0], TOWN_HEIGHT ], i ? pen.frame.white : DIM );
		TOWN_COLUMNS.forEach( ( right, column ) => {
			pen.text( values[column]!, [ left, y, right, TOWN_HEIGHT ], colors[column] ?? DIM, 2 );
		} );
	};
	row( 0, "Town", [ "Price", "24 hours", "Your shares pay out" ], [] );
	stocks.filter( stock => stock.key !== "index" ).forEach( ( stock, i ) => {
		row( i + 1, STOCK_NAMES[stock.key], [
			junkPriceText( stock.price ),
			junkChangeText( stock.before, stock.price ),
			marketAmount( stock.worth )
		], [ GOLD, changeColor( stock ), stock.worth ? GOLD : DIM ] );
	} );
}

/*
================
priceGraph

The price as a stepped line, since a price stands until the next trade, over
a faint fill. Equal neighbours share one rect. Three rules carry the prices;
the hover help names the time and price of each band.
================
*/
function priceGraph( pen: JunkPen, panel: UiRect, graph: JunkGraph ) {
	const x = panel[0] + PRICE_GUTTER, y = panel[1] + PLOT_INSET;
	const width = panel[2] - PRICE_GUTTER - PLOT_INSET, height = panel[3] - PLOT_INSET - TIME_GUTTER;
	const points = graph.points, last = points.length - 1;
	let low = Math.min( ...points ), high = Math.max( ...points );
	if ( low === high ) {
		const pad = Math.max( 1, Math.round( low * FLAT_SPAN / 2 ) );
		low = Math.max( 0, low - pad );
		high += pad;
	}
	const rowOf = ( price: number ) => Math.round( y + (height - LINE_WIDTH) * (high - price) / (high - low) );
	const columnOf = ( index: number ) => Math.round( x + width * index / points.length );
	const rect = ( r: UiRect, color: UiQuad["color"] ) => pen.paint.rect( pen.frame, { r, color } );
	for ( const price of [ high, (high + low) / 2, low ] ) {
		const row = rowOf( price );
		rect( [ x, row, width, 1 ], LINE );
		pen.text( junkPriceText( price ), [ panel[0], row - 9, PRICE_GUTTER - 6, 18 ], DIM, 2 );
	}
	for ( let start = 0; start <= last; ) {
		let end = start + 1;
		while ( end <= last && points[end] === points[start] ) end++;
		const from = columnOf( start ), to = columnOf( end ), row = rowOf( points[start]! );
		rect( [ from, row + LINE_WIDTH, to - from, y + height - row - LINE_WIDTH ], AREA );
		rect( [ from, row, to - from, LINE_WIDTH ], GOLD );
		if ( end <= last ) {
			const next = rowOf( points[end]! );
			rect( [ to, Math.min( row, next ), LINE_WIDTH, Math.abs( next - row ) + LINE_WIDTH ], GOLD );
		}
		start = end;
	}
	const span = points.length * graph.stepMs, times: UiRect = [ x, y + height + 2, width, TIME_GUTTER - 4 ];
	pen.text( agoText( span ), times, DIM );
	pen.text( "now", times, DIM, 2 );
	for ( let band = 0; band < HOVER_BANDS; band++ ) {
		const index = Math.round( last * (band + 1) / HOVER_BANDS );
		const help = `${agoText( (last - index) * graph.stepMs )}: ${junkPriceText( points[index]! )} gold`;
		pen.frame.controls.push( {
			id: "junk-point:" + band,
			kind: "region",
			label: help,
			helpText: help,
			rect: [ x + width * band / HOVER_BANDS, y, width / HOVER_BANDS, height ]
		} );
	}
}

/*
================
agoText
================
*/
function agoText( ms: number ): string {
	const hours = Math.round( ms / HOUR_MS );
	if ( hours < 1 ) return "now";
	return hours > HOURS_PER_DAY ? `${Math.round( hours / HOURS_PER_DAY )} days ago` : `${hours} h ago`;
}

// ============================================================================

/*
================
tradeColumn
================
*/
function tradeColumn( pen: JunkPen, stock: JunkStockView, market: JunkView ) {
	const { view } = pen, central = stock.key === "index", busy = junkBusy( view.game.junk ) || !!view.hud.dialog;
	const left = pen.px + SIDE_LEFT, inner = left + 8, width = SIDE_WIDTH - 16;
	let top = pen.py + BODY_TOP;
	pen.panel( [ left, top, SIDE_WIDTH, SHARES_HEIGHT ] );
	const profit = stock.worth - stock.cost;
	const rows: readonly (readonly [string, string, UiQuad["color"]])[] = [
		[ "Your shares", marketAmount( stock.shares ), pen.frame.white ],
		[ "You paid", marketAmount( stock.cost ), pen.frame.white ],
		[ "Pays out now", marketAmount( stock.worth ), GOLD ],
		[
			profit < 0 ? "Loss" : "Profit",
			(profit < 0 ? "-" : "") + marketAmount( Math.abs( profit ) ),
			profit === 0 ? DIM : profit < 0 ? REFUSED : OK
		],
		[ "Cash-out fee", `${market.feePercent}%`, DIM ]
	];
	rows.forEach( ( [caption, value, color], i ) => {
		line( pen, [ inner, top + 6 + i * ROW_HEIGHT, width, ROW_HEIGHT ], caption, value, color );
	} );
	top += SHARES_HEIGHT + SECTION_GAP;
	pen.text( "Hand in junk", [ inner, top, width, ROW_HEIGHT ], GOLD );
	pen.text(
		market.items ?
			`${marketAmount( market.items )} in your bag, worth ${marketAmount( market.value )} gold` :
			"None in your bag",
		[ inner, top + ROW_HEIGHT, width, ROW_HEIGHT ],
		market.items ? pen.frame.white : DIM
	);
	pen.button(
		"junk-deposit",
		central ? "Split over all five towns" : `Trade all for ${STOCK_NAMES[stock.key]} shares`,
		inner,
		top + 2 * ROW_HEIGHT + 4,
		width,
		busy || !market.items
	);
	top += DEPOSIT_HEIGHT + SECTION_GAP;
	if ( market.goldBuys ) {
		const able = Number( view.game.progression?.gold ?? 0 ) > 0;
		amountRow( pen, top, "Buy with gold", "buy", "Gold to spend", busy, able );
	} else {
		pen.text( "Buy with gold", [ inner, top, width, ROW_HEIGHT ], DIM );
		pen.text( "Not open yet: hand in junk for shares", [ inner, top + ROW_HEIGHT, width, ROW_HEIGHT ], DIM );
	}
	top += AMOUNT_HEIGHT;
	if ( central ) {
		pen.text( "Cash out", [ inner, top, width, ROW_HEIGHT ], GOLD );
		pen.button( "junk-sell", "Sell every share", inner, top + ROW_HEIGHT + 2, width, busy || !stock.shares );
	} else {
		amountRow( pen, top, "Cash out", "sell", "Shares to sell", busy, stock.shares > 0 );
	}
}

/*
================
amountRow

A typed amount with its Max and its button.
================
*/
function amountRow(
	pen: JunkPen,
	top: number,
	caption: string,
	kind: "buy" | "sell",
	placeholder: string,
	busy: boolean,
	able: boolean
) {
	const left = pen.px + SIDE_LEFT + 8, width = SIDE_WIDTH - 16, draft = pen.view.hud[kind];
	const action = 74, field = width - MAX_WIDTH - action - 8;
	pen.text( caption, [ left, top, width, ROW_HEIGHT ], GOLD );
	const y = top + ROW_HEIGHT + 2;
	pen.field( `junk-${kind}-amount`, draft, [ left, y, field, BUTTON_HEIGHT ], placeholder, JUNK_AMOUNT_DIGITS );
	pen.button( `junk-${kind}-max`, "Max", left + field + 4, y, MAX_WIDTH, busy || !able );
	pen.button(
		`junk-${kind}`,
		kind === "buy" ? "Buy" : "Cash out",
		left + width - action,
		y,
		action,
		busy || !able || !draft
	);
}

/*
================
question

The quote the player confirms: what goes in, what comes out, the fee, and
the price the trade leaves behind.
================
*/
function question( pen: JunkPen, dialog: JunkDialog, feePercent: number ) {
	const { order, quote } = dialog, waiting = junkBusy( pen.view.game.junk );
	const x = pen.px + (WINDOW_WIDTH - DIALOG_WIDTH) / 2, y = pen.py + (WINDOW_HEIGHT - DIALOG_HEIGHT) / 2;
	const box: UiRect = [ x, y, DIALOG_WIDTH, DIALOG_HEIGHT ];
	// The box stands over the window's own controls.
	pen.frame.controls.push( {
		id: "junk-question",
		kind: "region",
		label: junkOrderText( order ),
		rect: [ pen.px, pen.py + TAB_TOP, WINDOW_WIDTH, WINDOW_HEIGHT - TAB_TOP ]
	} );
	pen.paint.rect( pen.frame, { r: box, color: DIALOG_FILL } );
	pen.panel( box, GOLD );
	pen.text(
		`${junkOrderText( order )}: ${STOCK_NAMES[order.stock]}`,
		[ x, y + 8, DIALOG_WIDTH, ROW_HEIGHT ],
		GOLD,
		1
	);
	const gold = `${marketAmount( quote.gold )} gold`, shares = `${marketAmount( quote.shares )} shares`;
	const rows: (readonly [string, string])[] = order.kind === "sell" ?
		[
			[ "You sell", shares ],
			[ "Worth", gold ],
			[ `Fee (${feePercent}%)`, `${marketAmount( quote.fee )} gold` ],
			[ "You receive", `${marketAmount( quote.gold - quote.fee )} gold` ]
		] :
		[
			order.kind === "buy" ?
				[ "You pay", gold ] :
				[ `You hand in ${marketAmount( quote.items )} items`, gold ],
			[ "You receive", shares ]
		];
	rows.push( [ "Price afterwards", `${junkPriceText( quote.price )} gold` ] );
	rows.forEach( ( [caption, value], i ) => {
		line( pen, [ x + 20, y + 32 + i * ROW_HEIGHT, DIALOG_WIDTH - 40, ROW_HEIGHT ], caption, value );
	} );
	const buttons = y + DIALOG_HEIGHT - BUTTON_HEIGHT - 10, middle = x + DIALOG_WIDTH / 2;
	pen.button( "junk-confirm", "Confirm", middle - DIALOG_BUTTON - 6, buttons, DIALOG_BUTTON, waiting );
	pen.button( "junk-cancel", "Cancel", middle + 6, buttons, DIALOG_BUTTON );
}
