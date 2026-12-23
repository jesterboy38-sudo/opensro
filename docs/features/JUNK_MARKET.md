# Junk market

Port-only, custom. `SRO_JUNK_MARKET` (shard setting, Nomad variable `junk_market`), off by default. Off offers no row in
Gori's talk, answers every request `unavailable` and trades nothing, which is the original game.

Gori, the Magic POP operator of the towns (`NPC_CH_GACHA_OPERATOR`), runs a stock for each of the five towns: Jangan,
Donwhang, Hotan, Samarkand and Constantinople. Junk that players leave on the ground buys shares at its shop price, a part
of the gold spent in a town's shops lifts that town's shares, and shares cash out for gold. Gold buys the same shares once
the operator opens that door (`gold=1`); it is closed by default, so a new market starts on junk alone.

The later server places Gori in four of the towns. While the market is on he stands in Constantinople too
(world/simulation/npcjunkmarket.go). Every Gori trades every town.

## Junk (game/junkmarket)

Monster parts (`ITEM_ETC_ARCHEMY_MATERIAL_*`), alchemy elements (`ITEM_ETC_ARCHEMY_ELEMENT_*`), every attribute stone, the
magic stones that drop everywhere, the tablets of both, the speed tablets and the special recovery potions
(`ITEM_ETC_*_SPOTION_01`), unless an NPC of the shard sells that very item for any currency: shares are earned with drops,
never with bought goods. The market reads the shops' real stock, so where `SRO_SHOP_EXTRA_GOODS` sells the degree 9 and 10
stones, those are not taken; the tablets are what high-level monsters still leave.

Breaking bought gear into elements is no way around that: the elements fetch about an eighth of the gear's price, a third
at +12.

Arrows, bolts, elixirs, rondos, and the Luck, Steady, Immortal and Astral stones and tablets are not junk. A worn, bound,
rented, earned or starter-kit item is never taken, nor one a merchant would not pay for.

## Price and gold (domain/junkmarket.go)

The shape of a price is a straight line over the shares in existence, `P + 3 P^2 S / (2 D)`, and the gold the stock holds,
its pot, is spread over the area under it. A trade pays its part of that area, so the price slides during the trade. All
shares together are always worth exactly the pot: the market cannot run short and never creates gold.

- Junk that is handed in is destroyed, and its shop price joins the pot. That is the gold a merchant would have paid, so
  junk brings no more gold into the game than selling it does.
- A purchase has to bring 20 shares or more from each stock, so rounding never costs a player a noticeable part of it.
- A cash-out pays a fee that leaves the game. Pumping a stock with a second character only loses that fee.
- There are no shorts or longs.

## Shop earnings (action/junkmarket.go earnForTown)

A purchase for gold from a town's NPC pays `cut` percent of its price to that town's stock. The shop has just taken that
gold out of the game; the stock keeps a part of it in. Not counted: trade goods, which sell again, and buying back a sold
item, which would be a loop. A merchant buys back at three quarters of a price at the very most, so with the cut's upper
bound of 20 percent nobody gains by buying and reselling goods for the sake of the stock.

Earnings wait in the stock's reserve and join the pot by the minute, at most `growth` percent of the pot a day. The rest
waits for the next days. So there is no payday to buy in before, and one very large purchase makes a long climb rather than
a jump. A stock nobody holds a share of is paid nothing until somebody does. A stopped server pays for at most one hour.

Gold that joins or leaves a pot without shares moves every share's price alike. A later rule can therefore move gold from
one town's stock to another's, or to a new stock in `Stocks`, and create none.

## Central market

The central market is the average price of the five towns. Handing in there splits the junk evenly over them, and cashing
out sells every share in every town. It holds nothing itself.

## Settings

`SRO_JUNK_MARKET_RULES` replaces any of `start=1,depth=10000000,fee=5,cut=5,growth=10,gold=0`; a typo stops the boot while the
market is on.

| Name     | Is                                                      | Bounds         |
| -------- | ------------------------------------------------------- | -------------- |
| `start`  | the first share's price, in gold                        | 1 to 1,000,000 |
| `depth`  | the gold traded into a stock that doubles its price     | 1,000 to 10^15 |
| `fee`    | the percent of a cash-out that leaves the game          | 0 to 50        |
| `cut`    | the percent of a shop purchase its town's stock earns   | 0 to 20        |
| `growth` | the most a pot takes in of its earnings in a day        | 1 to 100       |
| `gold`   | 1 opens buying shares with gold, 0 closes it            | 0 or 1         |

A stock keeps the start and depth its shares were bought at; new ones reach it once nobody holds a share. The others apply
at the next start.

## Trades (action/junkmarket.go, data/store/junkmarket.go)

The window rides control opcode 23 both ways as JSON, and the server only ever answers a request, so a client without the
window never receives the frame and the release protocol stays as it is.

- `view` lists the towns, the central market and one graph (a day in 15 minute steps, a week in hours). `quote` prices a
  trade, `trade` settles it. A quote and a trade need Gori in reach.
- A trade repeats the stock's version from its quote. When another trade came first it refuses `moved`, and the window asks
  for a new quote that the player confirms again. A payment of earnings does not count: it lifts the price by less than a
  hundredth of a percent a minute.
- A trade is one store transaction over the character's gold and bag, each stock it touches, the account's shares, the
  price bars and `town_trades` rows. The shares belong to the account, not the character.
- The economy ledger books a buy and a cash-out as `junk_market`, and the item ledger books handed-in junk as sold.
- Switching the market off keeps every share and all of the gold in the store until it is on again.
