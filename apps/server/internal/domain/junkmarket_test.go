/*
===========================================================================

junkmarket_test.go - the town stocks' price: it can always pay, it makes no
gold, earnings lift it, and trading with oneself only costs the fee

===========================================================================
*/
package domain

import (
	"errors"
	"math/rand"
	"testing"
)

const testJunkFee = 5

/*
================
testJunkStock
================
*/
func testJunkStock() JunkStock {
	return JunkStock{Division: "test", Key: "jangan", Start: 1, Depth: 15_000_000}
}

/*
================
TestJunkMarketNeverRunsShort

Random crowds trade while the town earns, and then all cash out, in random
order. Gold in and earned must equal gold paid and burned and what still waits,
the shares must never be worth more than the pot, and the last one takes all.
================
*/
func TestJunkMarketNeverRunsShort(t *testing.T) {
	t.Parallel()
	const accounts, trades, rounds = 8, 300, 40
	for seed := int64(0); seed < rounds; seed++ {
		random := rand.New(rand.NewSource(seed))
		stock, held := testJunkStock(), [accounts]int64{}
		stock.Start = 1 + seed%7
		var in, out, burned, earned, nowMs int64
		sell := func(who int, shares int64) {
			next, trade, err := stock.Sell(shares, testJunkFee)
			if errors.Is(err, ErrJunkAmount) {
				return
			}
			if err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
			stock, held[who] = next, held[who]-shares
			out, burned = out+trade.Gold-trade.Fee, burned+trade.Fee
		}
		for range trades {
			part := random.Int63n(1 << (1 + random.Intn(26)))
			stock.Reserve, earned, nowMs = stock.Reserve+part, earned+part, nowMs+random.Int63n(2*junkMaxPayMs)
			before := stock.Price()
			if stock = stock.Paid(nowMs, 10); stock.Price() < before {
				t.Fatalf("seed %d: earnings lowered the price from %d to %d", seed, before, stock.Price())
			}
			who := random.Intn(accounts)
			if held[who] > 0 && random.Intn(2) == 0 {
				sell(who, 1+random.Int63n(held[who]))
			} else {
				gold := 1 + random.Int63n(1<<(4+random.Intn(34)))
				next, trade, err := stock.Buy(gold)
				if random.Intn(2) == 0 {
					next, trade, err = stock.Deposit(gold, 1)
				}
				if errors.Is(err, ErrJunkAmount) {
					continue
				}
				if err != nil {
					t.Fatalf("seed %d: %v", seed, err)
				}
				if trade.Gold > gold {
					t.Fatalf("seed %d: a budget of %d paid %d", seed, gold, trade.Gold)
				}
				stock, held[who], in = next, held[who]+trade.Shares, in+trade.Gold
			}
			if stock.Pot < 0 || stock.Supply > 0 && stock.Pot != stock.Proceeds(stock.Supply) {
				t.Fatalf("seed %d: %d gold, its shares are worth %d", seed, stock.Pot, stock.Proceeds(stock.Supply))
			}
		}
		for _, who := range random.Perm(accounts) {
			sell(who, held[who])
		}
		if stock.Pot < 0 || in+earned != out+burned+stock.Pot+stock.Reserve {
			t.Fatalf("seed %d: in %d, earned %d, out %d, burned %d, left %d and %d", seed, in, earned, out, burned, stock.Pot, stock.Reserve)
		}
	}
}

/*
================
TestJunkSelfPumpOnlyCostsTheFee

A player who lifts its own shares with a second account's gold, and then
cashes both out, ends below where it began.
================
*/
func TestJunkSelfPumpOnlyCostsTheFee(t *testing.T) {
	t.Parallel()
	const stake = 50_000_000
	for _, crowd := range []int64{0, 80_000_000} {
		stock := testJunkStock()
		if crowd > 0 {
			stock, _, _ = stock.Buy(crowd)
		}
		stock, main, _ := stock.Buy(stake)
		stock, alt, _ := stock.Buy(stake)
		stock, first, err := stock.Sell(main.Shares, testJunkFee)
		if err != nil {
			t.Fatal(err)
		}
		_, second, err := stock.Sell(alt.Shares, testJunkFee)
		if err != nil {
			t.Fatal(err)
		}
		paid, back := main.Gold+alt.Gold, first.Gold+second.Gold
		if back > paid {
			t.Fatalf("crowd %d: %d gold in, %d out before the fee", crowd, paid, back)
		}
		if net := back - first.Fee - second.Fee; net > paid*(100-testJunkFee)/100 {
			t.Fatalf("crowd %d: the pump kept %d of %d", crowd, net, paid)
		}
	}
}

/*
================
TestJunkPriceDoublesAtDepth

The setting's meaning: a stock that took in Depth gold trades at two times
its first price, and a trade moves the price the way it should.
================
*/
func TestJunkPriceDoublesAtDepth(t *testing.T) {
	t.Parallel()
	stock := testJunkStock()
	if got := stock.Price(); got != JunkPriceScale {
		t.Fatalf("first price %d", got)
	}
	bought, trade, err := stock.Buy(stock.Depth)
	if err != nil {
		t.Fatal(err)
	}
	if got := bought.Price(); got != 2*JunkPriceScale || trade.Price != got {
		t.Fatalf("price %d after %d gold, want %d", got, stock.Depth, 2*JunkPriceScale)
	}
	sold, _, err := bought.Sell(trade.Shares/2, testJunkFee)
	if err != nil {
		t.Fatal(err)
	}
	if sold.Price() >= bought.Price() || sold.Price() <= stock.Price() {
		t.Fatalf("a sale moved the price from %d to %d", bought.Price(), sold.Price())
	}
}

/*
================
TestJunkRefusals
================
*/
func TestJunkRefusals(t *testing.T) {
	t.Parallel()
	stock := testJunkStock()
	for _, gold := range []int64{-5, 0, junkMinShares - 1} {
		if _, _, err := stock.Buy(gold); !errors.Is(err, ErrJunkAmount) {
			t.Fatalf("a budget of %d: %v", gold, err)
		}
	}
	if _, _, err := stock.Buy(JunkMaxPot + 1); !errors.Is(err, ErrJunkFull) {
		t.Fatalf("past the most a stock holds: %v", err)
	}
	stock, trade, err := stock.Buy(JunkMaxPot)
	if err != nil || trade.Shares < 1 {
		t.Fatalf("the most a stock holds: %v", err)
	}
	if _, _, err := stock.Sell(trade.Shares+1, testJunkFee); !errors.Is(err, ErrJunkShares) {
		t.Fatalf("more shares than exist: %v", err)
	}
	if _, all, err := stock.Sell(trade.Shares, testJunkFee); err != nil || all.Gold > trade.Gold {
		t.Fatalf("cashing all out paid %d of %d: %v", all.Gold, trade.Gold, err)
	}
	// One coin's sale would be all fee: it is refused, not eaten.
	small, _, _ := testJunkStock().Buy(2 * junkMinShares)
	if _, _, err := small.Sell(1, testJunkFee); !errors.Is(err, ErrJunkAmount) {
		t.Fatalf("a sale worth only its fee: %v", err)
	}
}

/*
================
TestJunkEarnings

Earnings reach the shares at the daily limit and no faster, wait while nobody
holds one, and a purchase just before a payment gains less than its fee.
================
*/
func TestJunkEarnings(t *testing.T) {
	t.Parallel()
	const growth, minuteMs, minutes, earned = 10, int64(60_000), 24 * 60, int64(50_000_000)
	stock := testJunkStock()
	stock.Reserve = earned
	stock = stock.Paid(minuteMs, growth)
	if stock.Reserve != earned || stock.Pot != 0 {
		t.Fatalf("a town without owners was paid: %+v", stock)
	}
	stock, first, err := stock.Buy(10_000_000)
	if err != nil {
		t.Fatal(err)
	}
	supply, price := stock.Supply, stock.Price()
	late, second, _ := stock.Buy(10_000_000)
	late = late.Paid(stock.PaidMs+minuteMs, growth)
	if _, out, _ := late.Sell(second.Shares, testJunkFee); out.Gold-out.Fee >= second.Gold {
		t.Fatalf("a purchase just before a payment made %d of %d", out.Gold-out.Fee, second.Gold)
	}
	for range minutes {
		stock = stock.Paid(stock.PaidMs+minuteMs, growth)
	}
	// A tenth a day, paid by the minute, compounds to e^0.1.
	if grown := float64(stock.Pot) / float64(first.Gold); grown < 1.1 || grown > 1.106 {
		t.Fatalf("a day grew the pot by %.4f", grown)
	}
	if stock.Supply != supply || stock.Price() <= price*110/100-1 || stock.Pot+stock.Reserve != first.Gold+earned {
		t.Fatalf("after a day: %+v, price %d from %d", stock, stock.Price(), price)
	}
	// Three days without the server pay one hour.
	idle := stock.Paid(stock.PaidMs+3*junkDayMs, growth)
	if paid := idle.Pot - stock.Pot; paid != stock.Pot*growth/100/24 {
		t.Fatalf("a long stop paid %d", paid)
	}
}

/*
================
TestJunkOrderOverEveryTown

An order on the index splits a value to the last coin, prices as the average,
and selling out passes over the towns that hold nothing.
================
*/
func TestJunkOrderOverEveryTown(t *testing.T) {
	t.Parallel()
	legs := make([]JunkLeg, 5)
	for i := range legs {
		legs[i].Stock = testJunkStock()
	}
	order := JunkOrder{Stock: JunkIndex, Kind: JunkDeposit, Gold: 1_000_003, Items: 7, FeePercent: testJunkFee}
	trade, err := order.Settle(legs)
	if err != nil {
		t.Fatal(err)
	}
	var pots, items int64
	for _, leg := range legs {
		pots, items = pots+leg.Stock.Pot, items+leg.Trade.Items
	}
	if pots != order.Gold || trade.Gold != order.Gold || items != order.Items || legs[0].Stock.Pot != 200_001 || legs[4].Stock.Pot != 200_000 {
		t.Fatalf("split %+v into %+v", trade, legs)
	}
	legs[2] = JunkLeg{Stock: testJunkStock()}
	order.Kind = JunkSell
	trade, err = order.Settle(legs)
	if err != nil || trade.Gold != order.Gold-200_001 || trade.Price != JunkPriceScale {
		t.Fatalf("selling out gave %+v, %v", trade, err)
	}
	if _, err := order.Settle(legs); !errors.Is(err, ErrJunkShares) {
		t.Fatalf("selling out of nothing: %v", err)
	}
}
