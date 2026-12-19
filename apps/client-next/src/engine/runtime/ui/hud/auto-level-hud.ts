/*
===========================================================================

auto-level-hud.ts - the Skill window's two "auto level" toggles

Port-only, custom (#5934, experimentalGameplay.autoLevelTraining). v1.150
has no such automation; every tick below is the same single-step request
a player's own click already sends (training-hud.ts's planner), repeated
on a timer while a box stays checked. This file owns the two booleans and
the pacing clock; auto-level-window.ts draws the boxes it owns.

Auto Mastery repeats the open mastery's own "LEVEL UP" while it is still
trainable (masteryTrainingReason returns no reason: SP and the character
level cap both allow it). Auto Skill walks the mastery's own skill slots
(skill-layout.ts's skillUi, the table the grid itself renders from) and
trains whichever slot SkillSlot_Resolve still calls "learn". Both stop on
their own the moment nothing is left to train; neither sets a target past
what the mastery or the slot naturally allows.

Both run only while their box is checked and the mastery board is the
thing on screen; closing the Skill window, or picking another mastery,
calls reset() rather than carrying a stale state over.

===========================================================================
*/

import type { UiView } from "@/engine/contracts/ui";
import { masteryTrainingReason } from "@/engine/foundation/gameplay/skill-catalog";
import type { Progression } from "@/engine/foundation/gameplay/progression";
import { PRACTICE_MASTERY, PRACTICE_SKILL } from "@/engine/foundation/ui/practice-box";
import type { HudData } from "../frame/frame-contract";
import type { createTrainingHud } from "./training-hud";

// How often a checked box repeats its single training click. Matt's three
// clarifying answers (#5934): both boxes may run at once, each its own
// ~0.25s pace, and neither carries a target level - they stop only when
// SP or the character-level cap stops them.
const AUTO_LEVEL_TICK_MS = 250;

type TrainingHud = ReturnType<typeof createTrainingHud>;

/*
================
AutoLevelContext

What one tick needs to send the next step. ui.ts assembles this: it owns
skill-slot.ts (the "what's next in this mastery's grid" lookup), so
nextSkillId arrives already resolved rather than this file reaching for
that lookup itself.
================
*/
export interface AutoLevelContext {
	readonly view: UiView;
	readonly data: Pick<HudData, "masteryCosts" | "countries">;
	readonly selectedMastery: number;
	readonly progression: Progression;
	readonly nextSkillId: number | null;
	readonly planner: TrainingHud;
}

/*
================
buildAutoLevelContext

null while the window has nothing to act on yet: no progression (not in
world), no mastery picked, or the asset bundle hasn't loaded.
================
*/
export function buildAutoLevelContext(
	view: UiView,
	hudData: HudData | null,
	selectedMastery: number,
	planner: TrainingHud,
	nextSkillId: number | null
): AutoLevelContext | null {
	const progression = view.gameplay?.progression;
	if ( !progression || !hudData || !selectedMastery ) return null;
	return {
		view,
		data: { masteryCosts: hudData.masteryCosts, countries: hudData.countries },
		selectedMastery,
		progression,
		nextSkillId,
		planner
	};
}

/*
================
AutoLevelHud
================
*/
export interface AutoLevelHud {
	read(): { readonly mastery: boolean; readonly skill: boolean; };
	toggle( id: "mastery-auto-toggle" | "skill-auto-toggle" ): void;
	reset(): void;
	tick( now: number, ctx: AutoLevelContext | null ): void;
}

/*
================
createAutoLevelHud
================
*/
export function createAutoLevelHud(): AutoLevelHud {
	let mastery = false, skill = false, lastTickAt = 0;

	return {
		read: () => ({ mastery, skill }),
		toggle: id => {
			if ( id === "mastery-auto-toggle" ) mastery = !mastery;
			else skill = !skill;
		},
		reset: () => {
			mastery = false;
			skill = false;
		},
		tick( now, ctx ) {
			if ( !ctx || (!mastery && !skill) || now - lastTickAt < AUTO_LEVEL_TICK_MS ) return;
			if (
				mastery && ctx.selectedMastery &&
				!masteryTrainingReason( ctx.selectedMastery, ctx.progression, ctx.data.masteryCosts )
			) {
				ctx.planner.open( { mode: PRACTICE_MASTERY, id: ctx.selectedMastery }, ctx.view, ctx.data );
				ctx.planner.control( "skill-confirm-ok", ctx.view, ctx.data );
				lastTickAt = now;
				return;
			}
			if ( skill && ctx.nextSkillId !== null ) {
				ctx.planner.open( { mode: PRACTICE_SKILL, id: ctx.nextSkillId }, ctx.view, ctx.data );
				ctx.planner.control( "skill-confirm-ok", ctx.view, ctx.data );
				lastTickAt = now;
			}
		}
	};
}
