"""Exercise policy selection and the line protocol without a Docker daemon."""

import argparse
import io
import json
import sys
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from hanabi_live.cli import run_game
from hanabi_live.config import ROOT, settings
from hanabi_live.control_api import GameAPI
from hanabi_live.layout import make_layout
from hanabi_live.observation import Table
from hanabi_live.policy import policy_process, query


class ProtocolTests(unittest.IsolatedAsyncioTestCase):
    """Check stateful adapters with the same pipes used for live play."""

    async def test_demo_command(self):
        """A stateful process receives both players' turns, including the first."""
        # Check the actual command and working directory in the supplied config.
        args = argparse.Namespace(
            config=ROOT / "configs" / "play.toml", policy="demo", seed=0
        )
        name, seed, command, cwd, _ = settings(args)
        self.assertEqual((name, seed), ("demo", 0))
        self.assertEqual(cwd, ROOT / "configs")
        table = Table(make_layout(seed)[0], seat=0)
        legal = table.available()
        async with policy_process(command, cwd) as proc:
            action = await query(proc, table.view(legal), 5)
            self.assertIn(action, legal)
            table.apply(dict(turn_index=0, type=3, target=1, value=1))
            self.assertIsNone(await query(proc, table.view({}), 5))

    async def test_invalid_responses(self):
        """Missing, malformed, boolean, illegal or unsolicited actions are errors."""
        # Use a real child so closing stdout also exercises the EOF path.
        view = {"turn": 0, "active": 0, "seat": 0, "legal_actions": [1]}
        for line in (
            "wrong",
            "{}",
            '{"action":true}',
            '{"action":2}',
            '{"action":1}',
            "",
        ):
            program = f"import sys; input(); sys.stdout.write({line!r})"
            if line == '{"action":1}':
                view = dict(view, active=1, legal_actions=[])
            with self.subTest(line=line):
                async with policy_process(
                    [sys.executable, "-c", program], Path.cwd()
                ) as proc:
                    with self.assertRaises(ValueError if line else RuntimeError):
                        await query(proc, view, 2)

    async def test_timeout(self):
        """A hung model stops the game instead of getting a fallback action."""
        # Waiting for an extra observation makes the child hang until stdin closes.
        async with policy_process(
            [sys.executable, "-c", "import sys; sys.stdin.read()"], Path.cwd()
        ) as proc:
            with self.assertRaisesRegex(RuntimeError, "timed out"):
                await query(proc, {"turn": 0}, 0.05)

    async def test_fast_human(self):
        """An intervening human move must not skip a recurrent observation."""
        # Both players clue ones. After both moves the server also allows discards.
        table = Table(make_layout(0)[0], seat=0)
        plays = [dict(type=0, target=i, value=0) for i in range(5)]
        colors = [dict(type=2, target=1, value=i) for i in (0, 2, 3, 4)]
        ranks = [dict(type=3, target=1, value=i) for i in (1, 3, 4)]
        discards = [dict(move, type=1) for move in plays]
        opening = [json.dumps(m) for m in plays + colors + ranks]
        api = Mock(spec=GameAPI)
        status = dict(
            active_game_started=True,
            game_finished=False,
            actions=[],
            legal_actions=opening,
            current_turn_roster_player_id="Policy",
            final_score=0,
        )
        api.status.return_value = status
        api.act.side_effect = [
            dict(
                status,
                actions=[
                    dict(ranks[0], turn_index=0),
                    dict(ranks[0], turn_index=1, target=0),
                ],
                legal_actions=opening + [json.dumps(m) for m in discards],
            ),
            dict(
                status,
                game_finished=True,
                terminal_reason="normal",
                actions=[
                    dict(ranks[0], turn_index=0),
                    dict(ranks[0], turn_index=1, target=0),
                    dict(ranks[0], turn_index=2),
                ],
            ),
        ]

        # A missed human turn breaks the adapter's counter on the next decision.
        program = """
import json, sys
for turn, line in enumerate(sys.stdin):
    view = json.loads(line)
    assert view["turn"] == turn
    assert bool(view["legal_actions"]) == (turn % 2 == 0)
    print(json.dumps({"action": 15 if turn % 2 == 0 else None}), flush=True)
"""
        async with policy_process([sys.executable, "-c", program], Path.cwd()) as proc:
            await run_game(api, table, proc, 2)
        self.assertEqual([0, 2], [call.args[1] for call in api.act.call_args_list])

    async def test_fast_human_finishes_game(self):
        """An immediate last play must still have its own pre-action view."""
        # The first poll can contain the final move before we see its turn.
        table = Table(make_layout(0)[0], seat=1)
        table.strikes = 2
        api = Mock(spec=GameAPI)
        api.status.return_value = dict(
            active_game_started=True,
            game_finished=True,
            final_score=0,
            terminal_reason="strikeout",
            actions=[dict(turn_index=0, type=0, target=0, value=0)],
        )
        program = "import sys; input(); print('invalid reply', flush=True)"
        async with policy_process([sys.executable, "-c", program], Path.cwd()) as proc:
            with self.assertRaisesRegex(ValueError, "Expected one JSON reply"):
                await run_game(api, table, proc, 2)

    def test_unconfirmed_move(self):
        """A successful HTTP response alone cannot advance the policy."""
        # The control server accepts the deal, then omits the submitted action.
        created = dict(
            game_seed=0,
            game_id="g",
            seat_order=[1, 0],
            layout_source="payload",
            join_links={"Human": "/join/guest"},
        )
        with patch("urllib.request.build_opener") as opener:
            opener.return_value.open.side_effect = [
                io.BytesIO(json.dumps(created).encode()),
                io.BytesIO(b'{"actions": []}'),
            ]
            api = GameAPI(1234, 1235, "unused")
            self.assertEqual(
                api.create(0, *make_layout(0)), "http://localhost:1234/join/guest"
            )
            with self.assertRaisesRegex(RuntimeError, "did not confirm"):
                api.act('{"type":0,"target":3,"value":0}', 0)
