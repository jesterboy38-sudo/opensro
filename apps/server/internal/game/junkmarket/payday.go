/*
===========================================================================

payday.go - the clock that pays the towns' earnings to their shares

Port-only, custom (SRO_JUNK_MARKET). A stock's earnings wait in its reserve
(data/store/junkmarket.go JunkEarn) and join its pot a minute's worth at a
time, so a price climbs steadily and there is no payday to buy in before.

===========================================================================
*/
package junkmarket

import (
	"context"
	"time"

	log "github.com/sirupsen/logrus"
)

// payInterval is how often the stocks are paid.
const payInterval = time.Minute

/*
================
PayStore

The store door the clock needs.
================
*/
type PayStore interface {
	JunkPay(division string, growthPercent, barMs int64) error
}

/*
================
Run

Pays a division's stocks every payInterval until ctx ends. A failed pass is
logged; the next one pays for its time too.
================
*/
func Run(ctx context.Context, store PayStore, division string, rules Rules) {
	ticker := time.NewTicker(payInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := store.JunkPay(division, rules.GrowthPercent, BarMs); err != nil {
				log.WithError(err).Warn("junk market: paying the towns' earnings failed; retrying next pass")
			}
		}
	}
}
