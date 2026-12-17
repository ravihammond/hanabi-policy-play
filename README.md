# Hanabi Policy Play

Play one local, two-player game of [Hanabi Live](https://github.com/Hanabi-Live/hanabi-live) with a policy as your teammate. You play in the browser. The included demo uses simple rules, so your first game needs no checkpoint or account.

## Play a game

Install [Git](https://git-scm.com/downloads), [uv](https://docs.astral.sh/uv/getting-started/installation/) and [Docker with Compose v2 or later](https://docs.docker.com/compose/install/). Start Docker. Run these commands in a shell.

```sh
git clone https://github.com/ravihammond/hanabi-policy-play.git
cd hanabi-policy-play
uv run play.py
```

Open the printed **private localhost link** in your browser and leave the command running. The first build downloads and compiles the game. You can play, discard or give a clue using the normal game controls. The launcher prints the final score and removes the game's containers. Press **Ctrl+C** to stop early. Run the command again for another game.

| Command | What happens |
| --- | --- |
| `uv run play.py --check` | Test a policy decision without Docker |
| `uv run play.py --seed 6` | You take the first turn |
| `uv run play.py --seed 0` | The policy takes the first turn |

The game uses No Variant, five cards per player and eight starting clue tokens. Each unsigned 32-bit seed fixes the deck and seats through [JAX](https://github.com/jax-ml/jax) in [layout.py](layout.py). Policy randomness is independent. The server applies the rules and reports the score, including zero on three strikes.

## Play with your model

Give [the setup prompt](guides/play-with-your-policy.md) to a coding agent in your model repository. Alternatively, use [demo.py](demo.py) as a working example of the [policy protocol](guides/play-with-your-policy.md#policy-protocol).

Copy [play.toml](play.toml) to `play.local.toml`. Add one block per model. Replace the paths and arguments with your own. Only run commands you trust.

```toml
[policies.trained]
cwd = "/path/to/model-project"
command = ["/path/to/model-project/.venv/bin/python", "-u", "play_adapter.py", "--checkpoint", "best.pt"]
timeout = 120
```

```sh
uv run play.py --config play.local.toml --policy trained --check
uv run play.py --config play.local.toml --policy trained --seed 6
```

Set `policy = "trained"` at the top of that file to make it the default for that config. A relative `cwd` starts at the config file's directory. The adapter runs on your computer with its own dependencies and weights. The timeout is in seconds per reply, including initial loading. An illegal response, timeout or model failure stops the game.

For a separate evaluation in your own simulator, see [Compare a policy with WillFlame](guides/compare-with-willflame.md).

## Local setup

Docker builds PostgreSQL and a [pinned Hanabi Live fork revision](https://github.com/ravihammond/hanabi-live/tree/65fd05ac75ffc71e32b310e61b37da6bc19e26eb) with support for custom deals and private seats. It uses a separate Compose project, temporary database and loopback ports per game. The browser and policy need no server credentials. Keep the join link private. A closed tab can rejoin with the same link while the game runs.

If startup fails, confirm `docker info` and `docker compose version` work. If a model fails, run `--check` with the same config and send adapter logs to stderr. Run the local tests with `uv run python -m unittest discover -s tests`.

Hanabi Live retains its [GPL-3.0 license](https://github.com/Hanabi-Live/hanabi-live/blob/main/LICENSE). The Dockerfile fetches its source, removes unrelated administration routes and gives this app a separate session cookie.
