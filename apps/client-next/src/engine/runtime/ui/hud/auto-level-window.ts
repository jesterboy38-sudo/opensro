/*
===========================================================================

auto-level-window.ts - the mastery board's two "auto level" checkboxes

Port-only, custom (#5934). Two small toggles, drawn just under the
mastery icon on the Skill window's mastery board: Auto Mastery and Auto
Skill. auto-level-hud.ts owns whether each is checked and the pacing
clock behind them; this file only draws the boxes and labels, and lists
them as controls so ui.ts's existing click dispatch can reach them.

===========================================================================
*/

import type { UiRect } from "@/engine/contracts/ui";
import type { AutoLevelHud } from "./auto-level-hud";

const BOX = 12;
const GAP = 17;
const ON: readonly [number, number, number, number] = [ 0.3, 0.9, 0.5, 1 ];
const OFF: readonly [number, number, number, number] = [ 0.4, 0.4, 0.4, 1 ];

/*
================
AutoLevelPaint

The two primitives this draw needs, handed in by ui.ts, their owner.
================
*/
export interface AutoLevelPaint {
	rect( r: UiRect, color: readonly [number, number, number, number] ): void;
	label( value: string, x: number, y: number ): void;
	pushControl( control: { id: string; label: string; rect: UiRect; kind: "button"; selected: boolean; } ): void;
}

/*
================
drawAutoLevelToggles

bx, by match the mastery board's own anchor (the same one its name,
level and icon are drawn against); the two boxes sit in the gap below
the icon, above the skill grid.
================
*/
export function drawAutoLevelToggles( paint: AutoLevelPaint, hud: AutoLevelHud, bx: number, by: number ) {
	const state = hud.read();
	const rows: readonly [string, string, boolean][] = [
		[ "mastery-auto-toggle", "Auto Mastery", state.mastery ],
		[ "skill-auto-toggle", "Auto Skill", state.skill ]
	];
	rows.forEach( ( [id, text, on], i ) => {
		const r: UiRect = [ bx + 7, by + 45 + i * GAP, BOX, BOX ];
		paint.rect( r, on ? ON : OFF );
		paint.label( text, r[0] + BOX + 4, r[1] - 2 );
		paint.pushControl( { id, label: text, rect: r, kind: "button", selected: on } );
	} );
}
