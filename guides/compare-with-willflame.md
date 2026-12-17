# Build a Hanabi policy comparison with WillFlame

Give this file to a coding agent in the repository that contains your policy. This comparison runs independently in your simulator. You can skip the browser game and its setup.

Build a local command that answers two questions about a trained policy.

1. **Cross-play** — How many points does it score as WillFlame’s partner?
2. **Action agreement** — On the same turns in recorded WillFlame games, how often does it choose the same move?

Use two players, five cards per hand, No Variant and [H-Group](https://hanabi.github.io/) level 1. Reuse this repository’s simulator, checkpoint loader, observation encoder and evaluation code. Keep training unchanged. No account, web server or GUI is required.

## 1. Pin the original bot

Use the [original JavaScript bot](https://github.com/will-hanabi-bot/hanabi-bot) with Node.js 22.19.0. Create a disposable checkout. Save these steps in a repeatable setup script.

```sh
git clone https://github.com/will-hanabi-bot/hanabi-bot.git vendor/hanabi-bot
cd vendor/hanabi-bot
git checkout --detach 7fe96649b09476ed6f5b8f5bd53004ced3b3b396
base=https://raw.githubusercontent.com/Hanabi-Live/hanabi-live/495fd7f52c21dbed00e220c8b67c456eed1c8f6b/packages/game/src/json
curl -fsS "$base/variants.json" -o src/variants.json
curl -fsS "$base/suits.json" -o src/suits.json
```

[The bot’s variant loader](https://github.com/will-hanabi-bot/hanabi-bot/blob/7fe96649b09476ed6f5b8f5bd53004ced3b3b396/src/variants.js) starts two downloads at import time. [Hanabi Live moved the catalog](https://github.com/Hanabi-Live/hanabi-live/commit/352a7e00daaa51195f82fff447934a9f88ac1422). In this checkout only, replace both download blocks with local reads of the pinned files. Keep the existing lookup functions and game logic.

```js
import { readFileSync } from 'node:fs'
const load = file => JSON.parse(readFileSync(new URL(file, import.meta.url), 'utf8'))
const variants_promise = Promise.resolve(load('./variants.json'))
const colours_promise = Promise.resolve(load('./suits.json'))
```

Generate two reference replays from the bot’s directory. Save the printed scores and `seeds/{0,1}.json`. Reject incomplete traces missing the final type 4 marker.

```sh
mkdir -p seeds
node --experimental-strip-types src/self-play.js players=2 games=2 seed=0 convention=HGroup level=1
```

## 2. Translate cards and moves

The simulator owns the game. Export its **actual** deck after reset. Equal seed numbers across engines can produce different decks. Give the adapter seat 0’s initial five cards, seat 1’s initial five, then the draw pile in draw order. If reset cleared the dealt cards, restore the first ten entries from the initial hands. Verify all 50 cards. Each suit has 3, 2, 2, 2 and 1 copies of ranks 1 through 5. Seat 0 starts. Use `{suitIndex, rank}` with red, yellow, green, blue, purple numbered 0–4 and ranks 1–5.

Check the model’s color order. For [JAXMARL’s default R,Y,G,W,B](https://github.com/FLAIROx/JaxMARL/blob/3f4f3d3fc5de08cf179b6dae7db68d40abe85b5f/jaxmarl/environments/hanabi/hanabi_game.py#L21-L23), map white to purple and blue to blue. Use `[0,1,2,4,3]` in both directions for cards, color clues and stack comparisons. Convert zero-based ranks to bot ranks by adding 1.

Each card’s permanent `order` is its index in that deck. Track orders in simulator slot order. Translate both ways **before** removing a card. WillFlame stores the newest card first.

| Move | Bot `type` | Bot `target` | Bot `value` | Example JAXMARL action ID |
|---|---:|---|---|---|
| Play | 0 | card order | 0 | 5 + slot |
| Discard | 1 | card order | 0 | slot |
| Color clue | 2 | other seat | bot suit index | 10 + simulator color index |
| Rank clue | 3 | other seat | rank | 15 + rank − 1 |

For example, if the oldest card comes first, discarding slot 1 from `[0,1,2,3,4]` targets order 1. After drawing order 10 the hand becomes `[0,2,3,4,10]`. Playing slot 1 now targets order 2. Skip exhausted draws. Reserve ID 20 for the inactive seat if required by your simulator. Bot type 4 ends a trace.

## 3. Build a small Node adapter

Follow [upstream self-play](https://github.com/will-hanabi-bot/hanabi-bot/blob/7fe96649b09476ed6f5b8f5bd53004ced3b3b396/src/self-play.js). Import `HGroup`, `State`, `getVariant` and `Utils` from the same modules. Use a serial subprocess with one JSON request and response per line. Direct bot logging to stderr. Implement three operations.

**Start** resets the cache, seat, turn counter and game. Keep the full deck private to the adapter. Hide every draw belonging to the bot, including replacements.

```js
const variant = await getVariant('No Variant')
const names = ['Alice', 'Bob']
Utils.globalModify({ variant, playerNames: names, cache: new Map() })
let game = new HGroup(new State(names, botSeat, variant, {}), false, undefined, level)
game.catchup = true
function draw(playerIndex, order) {
  const card = playerIndex === botSeat ? { suitIndex: -1, rank: -1 } : deck[order]
  game = game.handle_action({ type: 'draw', playerIndex, order, ...card })
}
for (let i = 0; i < 10; i++) draw(Math.floor(i / 5), i)
```

**Choose** returns `await game.take_action()` only on the bot’s turn. Normalize omitted `value` to 0. **Apply** receives the move executed by either seat, including the bot.

Start at `t = 0`. For each `t > 0`, run `game = game.handle_action({type:'turn', num:t, currentPlayerIndex:actor})` exactly once, before **Choose** on a bot turn or before **Apply** on a policy turn. Increment `t` only after **Apply**.

```js
const order = game.state.cardOrder + 1
const event = Utils.performToAction(game.state, move, actor, deck)
game = game.handle_action(event)
if (simulatorDrew) draw(actor, order)
```

This conversion handles failed plays and the cards touched by clues. After each move, check `game.state.play_stacks`, `strikes` and `clue_tokens` against the simulator. Score by summing stack heights, even on three strikes. In JAXMARL use `state.fireworks.sum()` because `state.score` drops to zero on a strikeout.

## 4. Run both comparisons

Reset policy memory for each game. Use the policy’s usual inference mode and legal mask. Feed only its own seat’s observations. If the simulator shuffles seats, map physical seats to agent IDs before reading observations and writing actions. Update recurrent memory on partner turns if the model was trained that way. Keep policy randomness separate from deck generation.

For cross-play, run each seeded deal twice, switching the policy seat. Use this pseudocode for one game.

```python
while not env.terminal:
    actor = env.current_player
    policy.observe(env.view(policy_seat))
    move = bot.choose() if actor == bot_seat else encode(policy.act(), hands, actor)
    action = decode(move, hands, actor)
    assert action in env.legal_actions(actor)
    result = env.step(action)
    check_state(bot.apply(actor, move, result.drew), env)
    hands.update(actor, move, result.drew)
```

Read the terminal state before any automatic reset. For agreement, replay each recorded deck twice, once from each seat. Before each recorded move by that seat, compare the policy prediction to the recorded move after converting both to simulator actions. **Always advance with the recorded move**, even after disagreement. Report exact matches divided by decisions. Agreement measures imitation. A different legal move can be equally useful.

## 5. Verify and deliver

- Replay both reference games through the adapter for each bot seat. Match every requested action and the final stacked score. With the versions above, seed 0 scored 25 in 62 moves and seed 1 scored 21 in 65 moves. Stop at the trace marker even if the simulator allows more turns. Check both clue types, a failed play, a replacement draw and deck exhaustion.
- Log seed, seat, turn and both action formats on illegal moves, timeouts or state differences. Stop the failed game, count it separately and never substitute a move.
- Provide one runnable command with policy config, checkpoint, seed range, level and output path. Write JSON with the bot revision, inference settings, per-game results, requested/completed/failed counts, agreement counts, mean stacked score and three-strike rate by seat and overall. Use the same deals for every policy.
- Run the command on a real checkpoint and two seeds. Return the command, test results and example output. Identify any missing checkpoint or incompatible simulator behavior explicitly.
