"""Communicate with a policy running in its own Python environment."""

import asyncio
import json
from contextlib import AsyncExitStack, asynccontextmanager
from pathlib import Path

from hanabi_live.observation import Table


@asynccontextmanager
async def policy_process(command: list[str], cwd: Path):
    """Keep one process and its recurrent state alive for a single game."""
    # A new process resets memory between games and keeps it across turns.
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
    """Exchange one line per pre-action view, including other seats' turns."""
    # Wait for the reply before sending the next observation.
    try:
        async with asyncio.timeout(timeout):
            proc.stdin.write(json.dumps(view).encode() + b"\n")
            await proc.stdin.drain()
            line = await proc.stdout.readline()
    except TimeoutError as exc:
        raise RuntimeError(f"Policy timed out at turn {view['turn']}") from exc
    if not line:
        raise RuntimeError(f"Policy exited before replying at turn {view['turn']}")

    # Reject bad output before the server receives a move.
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
            raise ValueError(
                f"Policy in seat {view['seat']} must reply with null when another player acts"
            )
    elif type(choice) is not int or choice not in view["legal_actions"]:
        raise ValueError(
            f"Illegal policy action {choice!r} from seat {view['seat']} at turn {view['turn']}"
        )
    return choice


@asynccontextmanager
async def policy_team(seats: list[int], command: list[str], cwd: Path):
    """Give each policy its own process and recurrent memory for the game."""
    # Close earlier processes too if a later teammate fails to start.
    async with AsyncExitStack() as stack:
        processes = {}
        for seat, player in enumerate(seats):
            if player:
                processes[seat] = await stack.enter_async_context(
                    policy_process(command, cwd)
                )
        yield processes


async def observe(
    processes: dict, table: Table, legal: dict, timeout: float
) -> int | None:
    """Advance all observers once and keep only the active seat's choice."""
    # Preserve the direct exchange for the common two-player case.
    if len(processes) == 1:
        seat, proc = next(iter(processes.items()))
        return await query(proc, table.view(seat, legal), timeout)

    # Let independent models run concurrently. No policy sees another's mask.
    replies = await asyncio.gather(
        *(
            query(proc, table.view(seat, legal), timeout)
            for seat, proc in processes.items()
        )
    )
    return dict(zip(processes, replies)).get(table.active)
