/*
===========================================================================

wiring_junkmarket.go - opens Gori's junk market

Port-only, custom (SRO_JUNK_MARKET, off by default): with the flag on, the
shard's stocks are opened under the operator's rules, the action runtime
serves the window (game/action junkmarket.go) and a clock pays the towns'
earnings to their shares (game/junkmarket payday.go). Off, nothing is opened, the
window's lane answers "unavailable" and the gold and shares of an earlier run
wait in the store. Malformed rules stop the boot while the flag is on.

===========================================================================
*/
package main

import (
	"context"
	"fmt"
	"os"

	log "github.com/sirupsen/logrus"
	"golang.org/x/sync/errgroup"
	"opensro.online/server/internal/data/store"
	"opensro.online/server/internal/game/action"
	"opensro.online/server/internal/game/junkmarket"
)

/*
================
wireJunkMarket
================
*/
func wireJunkMarket(gameplay *gameplayPlane, authority *store.Store, shard string) (*action.JunkMarketDesk, error) {
	if authority == nil || !junkmarket.Enabled(os.Getenv(junkmarket.Env)) {
		return nil, nil
	}
	rules, err := junkmarket.ParseRules(os.Getenv(junkmarket.EnvRules))
	if err != nil {
		return nil, err
	}
	if err := authority.OpenJunkStocks(rules.Opening(shard)); err != nil {
		return nil, fmt.Errorf("junk market: %w", err)
	}
	desk := &action.JunkMarketDesk{Store: authority, Rules: rules}
	gameplay.items.JunkMarket = desk
	// The client learns at world entry that Gori offers it.
	gameplay.deps.JunkMarket = true
	log.Infof("junk market ON (%s, port-only, not native): a stock opens at %d gold a share, %d gold doubles the price of %v, %d%% of a cash-out leaves the game, a town's stock earns %d%% of its shop sales and takes in at most %d%% a day, buying with gold open: %t",
		junkmarket.Env, rules.Start, rules.Depth, junkmarket.Stocks, rules.FeePercent, rules.CutPercent, rules.GrowthPercent, rules.GoldBuys)
	return desk, nil
}

/*
================
goJunkMarket
================
*/
func (application *gameWorldApplication) goJunkMarket(ctx context.Context, group *errgroup.Group) {
	if application.authority == nil || application.junkMarket == nil {
		return
	}
	group.Go(func() error {
		junkmarket.Run(ctx, application.authority, application.shardID, application.junkMarket.Rules)
		return nil
	})
}
