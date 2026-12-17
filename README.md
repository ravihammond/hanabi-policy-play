# Hanabi Policy Play

Play [Hanabi Live](https://github.com/Hanabi-Live/hanabi-live) in your browser with **2 to 5 players**. You control one seat. Your chosen local policy plays all other seats. The included demo plays by simple rules. You can start without an account or a trained model.

## Start a game

1. Install [uv](https://docs.astral.sh/uv/getting-started/installation/) and [Docker with Compose v2 or later](https://docs.docker.com/compose/install/). Start Docker.
2. [Download and extract the ZIP](https://github.com/ravihammond/hanabi-policy-play/archive/refs/heads/main.zip) or clone [this repository](https://github.com/ravihammond/hanabi-policy-play). The ZIP works without Git.
3. Open a terminal in the folder containing `pyproject.toml` and run the following command. The first launch needs internet access to download dependencies and can take several minutes.

```sh
uv run hanabi-live
```

**Open the private localhost link printed in the terminal.** The browser does not open automatically. Keep the command running while you play. You can use the same link to rejoin. The launcher prints the final score and stops the game containers when the game ends. Press **Ctrl+C** to stop early.

The default two-player game uses the demo policy and seed 6. You go first. Run the command again for the same deal, or change the seed.

| Command | Result |
| --- | --- |
| `uv run hanabi-live --players 3` | Play with two policy teammates |
| `uv run hanabi-live --players 4 --seed 42` | Deal four hands with a reproducible seat order |
| `uv run hanabi-live --players 5 --seed 0 --human-seat 0` | Open a five-player game yourself |
| `uv run hanabi-live --check` | Check one decision per policy seat without Docker |
| `uv run hanabi-live --config configs/play.toml` | Use the supplied defaults even if a local config exists |

Set `players = 2`, `3`, `4` or `5` at the top of the config to save your preferred table size. The seed normally assigns seats. Use `human_seat = 0` to play first, or choose any seat up to `players - 1`. Reserving a seat keeps the deck and the relative order of the bots unchanged.

## Play with your own model

Give [the setup prompt](guides/play-with-your-policy.md) to a coding agent in your model project. It explains how to connect your evaluation code using the [policy protocol](guides/play-with-your-policy.md#policy-protocol). See [the demo policy](src/hanabi_live/demo.py) for a working example.

If you have no local config yet, copy [`configs/play.toml`](configs/play.toml) to `configs/play.local.toml`. Add a block for your adapter and replace the example paths. The command runs directly on your computer. Use your model environment’s interpreter and only run commands you trust.

```toml
[policies.trained]
cwd = "/path/to/model-project"
command = ["/path/to/model-project/.venv/bin/python", "-u", "play_adapter.py", "--checkpoint", "best.pt"]
timeout = 120
```

```sh
uv run hanabi-live --policy trained --check
uv run hanabi-live --policy trained --seed 6
```

The launcher reads one file. An explicit `--config` takes priority, followed by `configs/play.local.toml`, then `configs/play.toml`. Files are never merged. The `--players`, `--human-seat`, `--policy` and `--seed` flags override that file for one run. Set `policy = "trained"` at the top of the local file to make your model the default.

Choose a checkpoint trained for the requested player count. Each policy seat runs its own copy of the command with separate memory. A five-player game can load four copies of your model. Test the fit with `uv run hanabi-live --players 5 --policy trained --check`.

A relative `cwd` starts at the config file’s directory. The timeout applies to each reply in seconds, including model loading on the first turn. An invalid reply or timeout stops the game. Use `--check` to see adapter errors. If Docker fails to start, check `docker info` and `docker compose version`.

## How the game works

The game uses No Variant and eight starting clues. Each player starts with five cards in a two- or three-player game and four cards in a four- or five-player game. A seed from 0 to 4294967295 fixes the deck and seats through [JAX](https://github.com/jax-ml/jax). Model randomness is separate. The game server enforces the rules and scores zero on three strikes.

Docker builds the game from the [included Hanabi Live source](third_party/hanabi-live) under its [GPL-3.0 license](third_party/hanabi-live/LICENSE). Each game uses a temporary database and localhost ports. You can edit the included source and run the launcher again to rebuild.

For a separate experiment in your own simulator, see [Compare a policy with WillFlame](guides/compare-with-willflame.md).

## Repository map

| Path | Purpose |
| --- | --- |
| [`src/hanabi_live/`](src/hanabi_live/) | Launcher, seeded layout, observations and policy communication |
| [`configs/play.toml`](configs/play.toml) | Table size, seat, seed and policy commands |
| [`third_party/hanabi-live/`](third_party/hanabi-live/) | Browser, game rules, Go server, database schema and assets |
| [`docker/`](docker/) and [`docker-compose.yml`](docker-compose.yml) | Build the local source and isolate each game |
| [`tests/`](tests/) | Run `uv run python -m unittest discover -s tests` without Docker |

The launcher is [MIT licensed](LICENSE). The included game retains its [own license and attribution](third_party/hanabi-live/README.md).
