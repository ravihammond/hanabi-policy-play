"""Play one cooperative game of Hanabi with a local policy."""

import argparse
import asyncio
import json
import math
import subprocess
import sys
import tomllib
from contextlib import asynccontextmanager
from pathlib import Path

from layout import make_layout
from local_game import ROOT, GameAPI, local_game
from observation import Table


def settings(args: argparse.Namespace) -> tuple:
    """Select a named policy and resolve its working directory beside the config."""
    config = args.config.expanduser().resolve()
    data = tomllib.loads(config.read_text(encoding="utf-8"))
    name = args.policy or data["policy"]
    if name not in data["policies"]:
        raise ValueError(f"Choose a policy from {list(data['policies'])}")
    selected = data["policies"][name]
    command = selected["command"]
    if (
        not isinstance(command, list)
        or not command
        or not all(isinstance(word, str) and word for word in command)
    ):
        raise ValueError("command must be a nonempty list of strings")
    cwd = config.parent / Path(selected.get("cwd", ".")).expanduser()
    if not cwd.is_dir():
        raise ValueError(f"Policy directory does not exist: {cwd}")
    timeout = float(selected.get("timeout", 120))
    if not math.isfinite(timeout) or timeout <= 0:
        raise ValueError("timeout must be a positive number of seconds")
    seed = args.seed if args.seed is not None else data["seed"]
    return name, seed, command, cwd, timeout


@asynccontextmanager
async def policy_process(command: list[str], cwd: Path):
    """Keep one process and its recurrent state alive for a single game."""
    proc = await asyncio.create_subprocess_exec(
        *command, cwd=cwd, stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE
    )
    try:
        yield proc
    finally:
        proc.stdin.close()
        try:
            await asyncio.wait_for(proc.wait(), 2)
        except TimeoutError:
            proc.kill()
            await proc.wait()


async def query(proc, view: dict, timeout: float) -> int | None:
    """Exchange one line per pre-action view, including the human's turns."""
    try:
        async with asyncio.timeout(timeout):
            proc.stdin.write(json.dumps(view).encode() + b"\n")
            await proc.stdin.drain()
            line = await proc.stdout.readline()
    except TimeoutError as exc:
        raise RuntimeError(f"Policy timed out at turn {view['turn']}") from exc
    if not line:
        raise RuntimeError(f"Policy exited before replying at turn {view['turn']}")
    try:
        reply = json.loads(line)
    except ValueError as exc:
        raise ValueError(
            "Expected one JSON reply. Send policy logs to stderr."
        ) from exc
    if not isinstance(reply, dict) or "action" not in reply:
        raise ValueError('Expected a reply containing the key "action"')
    choice = reply["action"]
    if view["seat"] != view["active"]:
        if choice is not None:
            raise ValueError("Reply with a null action on the human's turn")
    elif type(choice) is not int or choice not in view["legal_actions"]:
        raise ValueError(f"Illegal policy action {choice!r} at turn {view['turn']}")
    return choice


async def run_game(api: GameAPI, table: Table, proc, timeout: float) -> None:
    """Advance only on confirmed server moves, delivering each view exactly once."""
    status = api.status()
    reported = -1
    while not status["game_finished"]:
        if proc.returncode is not None:
            raise RuntimeError(f"Policy exited early with status {proc.returncode}")
        if status.get("active_game_started"):
            actions = status["actions"]
            # A fast human can act before we process the bot's confirmation.
            # Preserve the intervening human-turn view for recurrent models.
            while table.turn < len(actions):
                if reported != table.turn:
                    if table.turn % 2 == table.seat:
                        raise RuntimeError("Unexpected action in the policy seat")
                    await query(proc, table.view({}), timeout)
                table.apply(actions[table.turn])
            expected = "Policy" if table.turn % 2 == table.seat else "Human"
            if status["current_turn_roster_player_id"] != expected or status[
                "final_score"
            ] != sum(table.stacks):
                raise RuntimeError(f"Game state mismatch at turn {table.turn}")
            if reported != table.turn:
                legal = table.legal(status["legal_actions"])
                move = await query(proc, table.view(legal), timeout)
                reported = table.turn
                if move is not None:
                    print(f"Turn {reported}: policy selected {move}", flush=True)
                    status = api.act(legal[move], reported)
                    continue
        await asyncio.sleep(0.25)
        status = api.status()
    print(f"Game over. Score {status['final_score']}/25 ({status['terminal_reason']}).")


async def play(args: argparse.Namespace) -> None:
    """Create a game and print a private browser link without opening a window."""
    name, seed, command, cwd, timeout = settings(args)
    deck, seats = make_layout(seed)
    table = Table(deck, seats.index(1))
    if args.check:
        # For a human opening, simulate one legal rank clue about the oldest card.
        async with policy_process(command, cwd) as proc:
            if table.seat == 1:
                await query(proc, table.view({}), timeout)
                table.apply(
                    dict(turn_index=0, type=3, target=1, value=deck[5]["rank"] + 1)
                )
            move = await query(proc, table.view(table.available()), timeout)
            print(f"Policy {name} returned legal action {move} from seat {table.seat}.")
        return
    with local_game() as api:
        async with policy_process(command, cwd) as proc:
            url = api.create(seed, deck, seats)
            first = "You go first" if table.seat else "The policy goes first"
            print(f"Policy {name} | Seed {seed} | {first}")
            print(
                f"Open this private link in your browser. Press Ctrl+C to stop.\n{url}",
                flush=True,
            )
            await run_game(api, table, proc, timeout)


def main() -> None:
    """Read CLI overrides and shut down visibly on policy or server errors."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", type=Path, default=ROOT / "play.toml")
    parser.add_argument("--policy", help="Policy name from the config file")
    parser.add_argument(
        "--check", action="store_true", help="Test one policy decision without Docker"
    )
    parser.add_argument("--seed", type=int, help="Unsigned 32-bit game seed")
    args = parser.parse_args()
    try:
        asyncio.run(play(args))
    except KeyboardInterrupt:
        sys.exit(130)
    except (
        KeyError,
        ValueError,
        OSError,
        RuntimeError,
        subprocess.SubprocessError,
    ) as exc:
        sys.exit(f"Game stopped: {exc}")


if __name__ == "__main__":
    main()
