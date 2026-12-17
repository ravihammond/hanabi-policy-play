"""Play one cooperative game of Hanabi with a local policy."""

import argparse
import asyncio
import subprocess
import sys
from contextlib import nullcontext
from pathlib import Path

from hanabi_live.config import settings
from hanabi_live.control_api import PLAYER_IDS, GameAPI
from hanabi_live.docker import local_game
from hanabi_live.observation import Table
from hanabi_live.policy import observe, policy_team


async def run_game(api: GameAPI, table: Table, processes: dict, timeout: float) -> None:
    """Advance only on confirmed server moves, delivering each view exactly once."""
    # Each server response can include several moves or repeat the same turn.
    status = api.status()
    reported = -1
    while True:
        for seat, proc in processes.items():
            if proc.returncode is not None:
                raise RuntimeError(
                    f"Policy in seat {seat} exited early with status {proc.returncode}"
                )
        if status.get("active_game_started"):
            actions = status["actions"]
            # A fast human can act before we process the bot's confirmation.
            # Preserve the intervening human-turn view for recurrent models.
            while table.turn < len(actions):
                if reported != table.turn:
                    if table.active in processes:
                        raise RuntimeError("Unexpected action in the policy seat")
                    await observe(processes, table, {}, timeout)
                table.apply(actions[table.turn])
            # A fast last move may already have ended the game.
            if status["game_finished"]:
                break

            expected = PLAYER_IDS[table.seats[table.active]]
            actor = status["current_turn_roster_player_id"]
            if actor != expected or status["final_score"] != sum(table.stacks):
                raise RuntimeError(f"Game state mismatch at turn {table.turn}")
            if reported != table.turn:
                legal = table.legal(status["legal_actions"])
                move = await observe(processes, table, legal, timeout)
                reported = table.turn
                if move is not None:
                    print(f"Turn {reported}: {expected} selected {move}", flush=True)
                    status = api.act(legal[move], reported)
                    continue
        await asyncio.sleep(0.25)
        status = api.status()
    print(f"Game over. Score {status['final_score']}/25 ({status['terminal_reason']}).")


async def check_team(table: Table, processes: dict, name: str, timeout: float) -> None:
    """Exercise one decision per policy without running Docker."""
    # Replay the opening in order so every adapter sees its complete history.
    last_policy = max(processes)
    for seat in range(last_policy + 1):
        # Only the fourth bot can still be waiting after three failed plays.
        if table.strikes == 3:
            raise RuntimeError(
                f"Check ended after three strikes before seat {last_policy} acted. "
                "Try another seed."
            )
        legal = table.available()
        move = await observe(processes, table, legal, timeout)
        if move is None:
            # The human gives a rank clue about the next seat's oldest card.
            target = (seat + 1) % table.players
            rank = table.view(seat, {})["hands"][target][0]["rank"]
            kind, value = 3, rank + 1
        else:
            print(f"Policy {name} returned legal action {move} from seat {seat}.")
            kind, target, value = legal[move]
        table.apply(dict(turn_index=seat, type=kind, target=target, value=value))


async def play(args: argparse.Namespace) -> None:
    """Create a game and print a private browser link without opening a window."""
    # Load JAX only when we need a deal. CLI help can start immediately.
    from hanabi_live.layout import make_layout

    config = settings(args)
    deck, seats = make_layout(config.seed, config.players, human_seat=config.human_seat)
    table = Table(deck, seats)

    # Both modes use the same adapters. Only a live game needs the server.
    game = nullcontext() if args.check else local_game()
    with game as api:
        async with policy_team(seats, config.command, config.cwd) as processes:
            if args.check:
                await check_team(table, processes, config.name, config.timeout)
                return
            url = api.create(config.seed, deck, seats)
            order = ", ".join(PLAYER_IDS[player] for player in seats)
            print(
                f"Policy {config.name} | Seed {config.seed} | {config.players} players | Turn order: {order}"
            )
            print(
                f"Open this private link in your browser. Press Ctrl+C to stop.\n{url}",
                flush=True,
            )
            await run_game(api, table, processes, config.timeout)


def main() -> None:
    """Read CLI overrides and shut down visibly on policy or server errors."""
    # Leave unspecified flags empty so the chosen file supplies their values.
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", type=Path)
    parser.add_argument("--policy", help="Policy name from the config file")
    parser.add_argument(
        "--check", action="store_true", help="Test each policy seat without Docker"
    )
    parser.add_argument(
        "--players", type=int, choices=range(2, 6), help="Total players including you"
    )
    parser.add_argument(
        "--human-seat", type=int, help="Reserve a seat for yourself (0 opens)"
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
