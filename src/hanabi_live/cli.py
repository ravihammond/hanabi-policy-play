"""Play one cooperative game of Hanabi with a local policy."""

import argparse
import asyncio
import subprocess
import sys
from pathlib import Path

from hanabi_live.config import settings
from hanabi_live.control_api import GameAPI
from hanabi_live.docker import local_game
from hanabi_live.observation import Table
from hanabi_live.policy import policy_process, query


async def run_game(api: GameAPI, table: Table, proc, timeout: float) -> None:
    """Advance only on confirmed server moves, delivering each view exactly once."""
    # Each server response can include several moves or repeat the same turn.
    status = api.status()
    reported = -1
    while True:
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
            # A fast last move may already have ended the game.
            if status["game_finished"]:
                break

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
    # Load JAX only when we need a deal. CLI help can start immediately.
    from hanabi_live.layout import make_layout

    name, seed, command, cwd, timeout = settings(args)
    deck, seats = make_layout(seed)
    # The roster is [Human, Policy]. Seat zero always makes the opening move.
    table = Table(deck, seat=0 if seats[0] == 1 else 1)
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
    # Leave unspecified flags empty so the chosen file supplies their values.
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", type=Path)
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
