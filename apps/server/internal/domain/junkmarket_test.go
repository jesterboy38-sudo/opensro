/*
===========================================================================

junkmarket_test.go - the junk market's curve: it can always pay, it makes no
gold, and trading with oneself only costs the fee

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
	return JunkStock{Division: "test", Key: "arrows", Start: 1, Depth: 15_000_000}
}

/*
================
TestJunkMarketNeverRunsShort

Random crowds trade and then all cash out, in random order. Gold in must
equal gold paid, burned and left as rounding, and the stock must never owe.
================
*/
func TestJunkMarketNeverRunsShort(t *testing.T) {
	t.Parallel()
	const accounts, trades, rounds = 8, 300, 40
	for seed := int64(0); seed < rounds; seed++ {
		random := rand.New(rand.NewSource(seed))
		stock, held := testJunkStock(), [accounts]int64{}
		stock.Start = 1 + seed%7
		var in, out, burned int64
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
			if stock.Pot < 0 || stock.Pot < stock.Proceeds(stock.Supply) {
				t.Fatalf("seed %d: %d gold cannot pay %d", seed, stock.Pot, stock.Proceeds(stock.Supply))
			}
		}
		for _, who := range random.Perm(accounts) {
			sell(who, held[who])
		}
		if stock.Pot < 0 || in != out+burned+stock.Pot {
			t.Fatalf("seed %d: in %d, out %d, burned %d, left %d", seed, in, out, burned, stock.Pot)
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
	for _, gold := range []int64{-5, 0} {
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
	small, _, _ := testJunkStock().Buy(1)
	if _, _, err := small.Sell(small.Supply, testJunkFee); !errors.Is(err, ErrJunkAmount) {
		t.Fatalf("a sale worth only its fee: %v", err)
	}
}
