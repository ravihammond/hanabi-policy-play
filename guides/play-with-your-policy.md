# Connect my policy to a local Hanabi game

Use this file as the task for a coding agent in the repository that contains my Hanabi policy.

Let me play a No Variant game for 2 to 5 players with my trained model in the browser. Use [Hanabi Policy Play](https://github.com/ravihammond/hanabi-policy-play) for the game. Keep my model, weights and training code in this repository.

## Set up the game

1. Find my evaluation command, checkpoint loader, input encoder, action mapping and recurrent state handling. Reuse them. Identify a checkpoint that supports my requested player count. If I did not specify a count, use the checkpoint’s training count, or two players if it supports several. If none is available, finish the demo and adapter tests and report what is missing.
2. Check `uv --version`, `docker info` and `docker compose version`. Use [uv](https://docs.astral.sh/uv/getting-started/installation/) and [Docker Compose v2 or later](https://docs.docker.com/compose/install/). The first setup needs internet access for dependencies.
3. Keep the game in a separate directory beside my project. Reuse an existing copy, extract the [ZIP](https://github.com/ravihammond/hanabi-policy-play/archive/refs/heads/main.zip) or run `git clone https://github.com/ravihammond/hanabi-policy-play.git`. The ZIP includes the game source and works without Git.
4. Run all launcher commands from the game directory containing `pyproject.toml`. Check the supplied demo first.

```sh
uv run hanabi-live --config configs/play.toml --check
```

## Policy protocol

Read `demo.py` and `observation.py` under `src/hanabi_live/` in the game directory. Create a small adapter in **my model project**. The launcher starts one adapter process per policy seat. Each loads the same checkpoint once, keeps independent memory and reads one UTF-8 JSON line before every move, including all teammates’ turns. Send one JSON line back immediately. Flush stdout. Send all logging to stderr. Exit on EOF.

| Field | Meaning |
| --- | --- |
| `turn`, `seat`, `active` | Zero-based turn, policy seat and acting seat. Seat 0 starts. |
| `hands[seat]` | Cards from oldest to newest. Each has a permanent `order` and remaining literal clue possibilities `colors` and `ranks`. Only cards outside this policy’s hand have actual `color` and `rank`. |
| `stacks`, `clues`, `strikes`, `deck_size` | Five stack heights, available clues, strikes taken and cards left to draw. |
| `discards` | Revealed cards with `order`, `color` and `rank`, including failed plays. |
| `last_action` | Initially null. Then `actor` and `action`, plus `touched` orders for a clue or `order`, `color`, `rank` and `failed` for a departing card. |
| `legal_actions` | Legal policy action IDs. Empty whenever another seat acts. |

Colors 0–4 mean red, yellow, green, white (shown as purple), blue. Ranks 0–4 mean cards 1–5. At height 0, rank 0 is playable. Use `n = len(view["hands"])` for the player count. Keep the initial hand width `h` for the whole game, even after the deck runs out.

| Players | Width `h` | Discard | Play | Color clue | Rank clue |
| --- | --- | --- | --- | --- | --- |
| 2 | 5 | 0–4 | 5–9 | 10–14 | 15–19 |
| 3 | 5 | 0–4 | 5–9 | 10–19 | 20–29 |
| 4 | 4 | 0–3 | 4–7 | 8–22 | 23–37 |
| 5 | 4 | 0–3 | 4–7 | 8–27 | 28–47 |

Discard with `slot`. Play with `h + slot`. Clue IDs use blocks of five values per teammate, starting with the next seat. Use the giver’s physical seat for `actor`. For `last_action`, this is the previous actor.

```python
offset = (target - actor - 1) % n  # target must differ from actor
color_id = 2 * h + 5 * offset + color
rank_id = 2 * h + 5 * (n - 1) + 5 * offset + rank
```

For example, in a five-player game a clue about ones from seat 1 to seat 0 has ID 43.

Slot 0 is the oldest card. If the model uses newest first, reverse the occupied slots on input and convert its output back. After a removal, cards shift and any replacement is appended. A card’s `order` stays fixed. Never reconstruct the deck from the seed or give the model hidden card identities.

## Implement the adapter

Use this Python sketch as a guide. Replace the model functions with this project's actual interfaces. Preserve evaluation preprocessing, legal masking, action selection and memory update timing. If the model uses a no-op for inactive turns, keep it internal.

```python
import json
import sys
from contextlib import redirect_stdout

with redirect_stdout(sys.stderr):
    model, memory = load_for_evaluation()
for line in sys.stdin:
    view = json.loads(line)
    action = None
    with redirect_stdout(sys.stderr):
        # Update once per observation if required by the training convention.
        features, memory = encode_and_update(view, memory)
        if view["seat"] == view["active"]:
            mask = to_model_mask(view["legal_actions"], view)
            prediction = model.choose(features, mask)
            action = int(to_game_id(prediction, view))
            if action not in view["legal_actions"]:
                raise ValueError(f"Illegal action {action}")
    print(json.dumps({"action": action}), flush=True)
```

Whenever another seat acts, reply with `{"action":null}`. On the policy turn return an integer, for example `{"action":15}` for a legal clue about ones in a two-player game. Do not substitute another move on failure.

## Connect and verify

Copy `configs/play.toml` to `configs/play.local.toml` unless the local file already exists. Preserve existing entries. Add a block for the trained policy using the model environment’s interpreter. Replace every example path and flag. A relative `cwd` starts at the config file’s directory. Keep local paths and checkpoints out of version control.

```toml
[policies.trained]
cwd = "/path/to/model-project"
command = ["/path/to/model-project/.venv/bin/python", "-u", "play_adapter.py", "--checkpoint", "best.pt"]
timeout = 120
```

The launcher uses `configs/play.local.toml` automatically when present, so `--config configs/play.local.toml` is optional. It reads one file and never merges settings. Use a separate name for each policy. Set `players` at the top of the file to the supported count. Set `policy` and `seed` there too. Check that the machine can load one copy of the checkpoint per policy seat.

Run these commands at the selected count. The check exercises each bot once and simulates a human rank clue if needed. If three strikes end the check early, retry with a different seed. `--human-seat 0` lets me open. Seat 1 puts a bot first. Omit the flag for seeded seating.

```sh
uv run hanabi-live --policy trained --check --seed 6 --human-seat 0
uv run hanabi-live --policy trained --check --seed 0 --human-seat 1
uv run hanabi-live --policy trained --seed 6
```

Compare a known observation, legal mask and deterministic prediction against offline evaluation. Check a replacement draw and both clue types, including targets across seat zero. Verify one legal reply from each bot between my turns. Confirm that inactive adapters receive no legal actions and that each adapter sees only its teammates’ cards.

Leave a fresh game running for me. The launcher prints a private localhost link. Give me that link to open manually, the exact restart command, selected checkpoint and test results. Explain any unresolved mismatch.
