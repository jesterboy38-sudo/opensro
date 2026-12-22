# Junk market

Port-only, custom. `SRO_JUNK_MARKET` (shard setting, Nomad variable `junk_market`), off by default. Off offers no row in
Gori's talk, answers every request `unavailable` and trades nothing, which is the original game.

Gori, the Magic POP operator of the towns (`NPC_CH_GACHA_OPERATOR`), runs a stock for each kind of junk players leave on
the ground. Handing in junk buys shares at its shop price, and shares cash out for gold. Gold buys the same shares once the
operator opens that door (`gold=1`); it is closed by default, so a new market starts on junk alone.

## Stocks (game/junkmarket)

| Stock    | Takes                                                                                       |
| -------- | ------------------------------------------------------------------------------------------- |
| `arrows` | `ITEM_ETC_AMMO_ARROW_01`                                                                    |
| `bolts`  | `ITEM_ETC_AMMO_BOLT_01`                                                                     |
| `stones` | every attribute stone, and the magic stones that drop everywhere                            |

Luck, Steady, Immortal and Astral stones, elixirs and tablets are not junk. A worn, bound, rented, earned or starter-kit
item is never taken, nor one a merchant would not pay for.

## Price and gold (domain/junkmarket.go)

The price is a straight line over the shares in existence, `P + 3 P^2 S / (2 D)`, and a trade pays the area under it, so
the price slides during the trade. The gold a stock holds is therefore never less than what all of its shares would pay
out: the market cannot run short and never creates gold.

- Junk that is handed in is destroyed, and its shop price joins the stock. That is the gold a merchant would have paid,
  so junk brings no more gold into the game than selling it does.
- A cash-out pays a fee that leaves the game. Pumping a stock with a second character only loses that fee.
- There are no shorts or longs.

## Settings

`SRO_JUNK_MARKET_RULES` replaces any of `start=1,arrows=25000,bolts=25000,stones=1500000,fee=5,gold=0`; a typo stops the boot while the market is on.

| Name    | Is                                            | Bounds            |
| ------- | --------------------------------------------- | ----------------- |
| `start` | the first share's price, in gold              | 1 to 1,000,000    |
| `arrows`, `bolts`, `stones` | the gold in that stock that doubles its price | 1,000 to 10^15 |
| `fee`   | the percent of a cash-out that leaves the game | 0 to 50           |
| `gold`  | 1 opens buying shares with gold, 0 closes it  | 0 or 1            |

A stock keeps the start and depth its shares were bought at; new ones reach it once nobody holds a share. The fee and the
gold door apply at once. The depths differ because an arrow is worth 1 gold in a shop and a stone thousands: on junk alone one
depth for all would leave the arrow and bolt prices still.

## Trades (action/junkmarket.go, data/store/junkmarket.go)

The window rides control opcode 23 both ways as JSON, and the server only ever answers a request, so a client without the
window never receives the frame and the release protocol stays as it is.

- `view` lists the stocks and one graph (a day in 15 minute steps, a week in hours). `quote` prices a trade, `trade`
  settles it. A quote and a trade need Gori in reach.
- A trade repeats the stock's version from its quote. When another trade came first it refuses `moved`, and the window asks
  for a new quote that the player confirms again.
- A trade is one store transaction over the character's gold and bag, the stock, the account's shares, the price bar and a
  `junk_trades` row. The shares belong to the account, not the character.
- The economy ledger books a buy and a cash-out as `junk_market`, and the item ledger books handed-in junk as sold.
- Switching the market off keeps every share and all of the gold in the store until it is on again.
