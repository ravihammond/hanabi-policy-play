"""Exercise policy selection and the line protocol without a Docker daemon."""

import argparse
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import AsyncMock, Mock

from layout import make_layout
from local_game import GameAPI
from observation import Table
from play import ROOT, policy_process, query, run_game, settings


class ProtocolTests(unittest.IsolatedAsyncioTestCase):
    async def test_demo_command(self):
        """A stateful process receives both players' turns, including the first."""
        args = argparse.Namespace(config=ROOT / "play.toml", policy="demo", seed=0)
        name, seed, command, cwd, _ = settings(args)
        self.assertEqual((name, seed), ("demo", 0))
        self.assertEqual(cwd, ROOT)
        table = Table(make_layout(seed)[0], seat=0)
        legal = dict.fromkeys(range(5, 20))
        async with policy_process(command, cwd) as proc:
            action = await query(proc, table.view(legal), 5)
            self.assertIn(action, legal)
            table.apply(dict(turn_index=0, type=3, target=1, value=1))
            self.assertIsNone(await query(proc, table.view({}), 5))

    async def test_invalid_responses(self):
        """Missing, malformed, boolean, illegal or unsolicited actions are errors."""
        view = {"turn": 0, "active": 0, "seat": 0, "legal_actions": [1]}
        proc = Mock()
        proc.stdin.drain = AsyncMock()
        for line in (b"wrong", b"{}", b'{"action":true}', b'{"action":2}', b""):
            proc.stdout.readline = AsyncMock(return_value=line)
            with self.subTest(line=line), self.assertRaises((ValueError, RuntimeError)):
                await query(proc, view, 1)
        proc.stdout.readline = AsyncMock(return_value=b'{"action":1}')
        with self.assertRaises(ValueError):
            await query(proc, dict(view, active=1, legal_actions=[]), 1)

    async def test_timeout(self):
        """A hung model stops the game instead of getting a fallback action."""
        async with policy_process(
            [sys.executable, "-c", "import time; time.sleep(5)"], Path.cwd()
        ) as proc:
            with self.assertRaisesRegex(RuntimeError, "timed out"):
                await query(proc, {"turn": 0}, 0.01)

    async def test_fast_human(self):
        """An intervening human move must not skip a recurrent observation."""
        deck, _ = make_layout(0)
        table = Table(deck, 0)
        api = Mock()
        first = dict(type=3, target=1, value=1)
        human = dict(type=3, target=0, value=1)
        status = {
            "active_game_started": True,
            "game_finished": False,
            "actions": [],
            "legal_actions": [],
            "current_turn_roster_player_id": "Policy",
            "final_score": 0,
        }
        api.status.return_value = status
        api.act.side_effect = [
            dict(
                status, actions=[dict(first, turn_index=0), dict(human, turn_index=1)]
            ),
            {"game_finished": True, "final_score": 0, "terminal_reason": "normal"},
        ]
        table.legal = Mock(return_value={15: json.dumps(first)})
        proc = Mock(returncode=None)
        proc.stdin.drain = AsyncMock()
        proc.stdout.readline = AsyncMock(
            side_effect=[
                b'{"action":15}',
                b'{"action":null}',
                b'{"action":15}',
            ]
        )
        await run_game(api, table, proc, 2)
        views = [json.loads(call.args[0]) for call in proc.stdin.write.call_args_list]
        self.assertEqual([0, 1, 2], [v["turn"] for v in views])
        self.assertEqual([], views[1]["legal_actions"])
        self.assertEqual([0, 2], [call.args[1] for call in api.act.call_args_list])

    def test_unconfirmed_move(self):
        """A successful HTTP response alone cannot advance the policy."""
        api = GameAPI(1234, 1235, "unused")
        api.session = "/test"
        api._call = Mock(return_value={"actions": []})
        with self.assertRaisesRegex(RuntimeError, "did not confirm"):
            api.act('{"type":0,"target":3,"value":0}', 0)
