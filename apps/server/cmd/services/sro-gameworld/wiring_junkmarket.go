/*
===========================================================================

wiring_junkmarket.go - opens Gori's junk market

Port-only, custom (SRO_JUNK_MARKET, off by default): with the flag on, the
shard's stocks are opened under the operator's rules and the action runtime
serves the window (game/action junkmarket.go). Off, nothing is opened, the
window's lane answers "unavailable" and the gold and shares of an earlier run
wait in the store. Malformed rules stop the boot while the flag is on.

===========================================================================
*/
package main

import (
	"fmt"
	"os"

	log "github.com/sirupsen/logrus"
	"opensro.online/server/internal/data/store"
	"opensro.online/server/internal/game/action"
	"opensro.online/server/internal/game/junkmarket"
)

/*
================
wireJunkMarket
================
*/
func wireJunkMarket(gameplay *gameplayPlane, authority *store.Store, shard string) error {
	if authority == nil || !junkmarket.Enabled(os.Getenv(junkmarket.Env)) {
		return nil
	}
	rules, err := junkmarket.ParseRules(os.Getenv(junkmarket.EnvRules))
	if err != nil {
		return err
	}
	if err := authority.OpenJunkStocks(rules.Opening(shard)); err != nil {
		return fmt.Errorf("junk market: %w", err)
	}
	gameplay.items.JunkMarket = &action.JunkMarketDesk{Store: authority, Rules: rules}
	// The client learns at world entry that Gori offers it.
	gameplay.deps.JunkMarket = true
	log.Infof("junk market ON (%s, port-only, not native): a stock opens at %d gold a share, %v gold doubles the price of %v, %d%% of a cash-out leaves the game, buying with gold open: %t",
		junkmarket.Env, rules.Start, rules.Depths, junkmarket.Stocks, rules.FeePercent, rules.GoldBuys)
	return nil
}
