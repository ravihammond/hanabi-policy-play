"""Examples of the two-player action and information boundary."""

import json
import unittest

from hanabi_live.demo import choose
from hanabi_live.observation import Table


def card(color, rank):
    """Make a zero-based test identity."""
    # Use the same field names as the deck sent to the server.
    return {"color": color, "rank": rank}


def deal():
    """Use a small known deal with two replacements."""
    # The first two groups of five are the starting hands.
    return [
        card(3, 1),
        card(1, 0),
        card(3, 0),
        card(1, 1),
        card(0, 3),
        card(4, 0),
        card(2, 1),
        card(2, 0),
        card(2, 1),
        card(4, 1),
        card(0, 2),
        card(1, 3),
    ]


def game():
    """Start the known deal with the policy in seat zero."""
    # The policy acts before its teammate.
    return Table(deal(), [1, 0])


def apply(table, kind, target, value=0):
    """Append a server action with an explicit turn number."""
    # Matching the current turn lets us replay several moves in order.
    table.apply(dict(turn_index=table.turn, type=kind, target=target, value=value))


def wire(kind, target, value=0):
    """Match the Go server's compact serialization."""
    # Preserve exact spacing when checking which string goes back to Go.
    return json.dumps(
        dict(type=kind, target=target, value=value), separators=(",", ":")
    )


class ObservationTests(unittest.TestCase):
    def test_hidden_and_undrawn_cards_do_not_change_view(self):
        """A policy sees the same opening for any permutation of hidden cards."""
        # Swap an unseen draw with a hidden card before dealing.
        deck = deal()
        deck[0], deck[11] = deck[11], deck[0]
        a, b = game(), Table(deck, [1, 0])
        self.assertEqual(a.view(0, {}), b.view(0, {}))
        view = a.view(0, {})
        self.assertNotIn("color", view["hands"][0][0])
        self.assertNotIn("rank", view["hands"][0][0])
        self.assertEqual(4, view["hands"][1][0]["color"])
        self.assertNotIn("seed", view)
        self.assertNotIn("deck", view)

    def test_clue_knowledge_and_hand_motion(self):
        """Translate purple to white and retain negative clues after a draw."""
        # Mark the ones first, then identify both purple cards in the other hand.
        table = game()
        apply(table, 3, 1, 1)
        self.assertEqual(table.last_action["touched"], [5, 7])
        self.assertEqual(table.possible[5]["ranks"], [0])
        apply(table, 2, 0, 4)
        self.assertEqual(table.last_action["action"], 13)
        self.assertEqual(table.last_action["touched"], [0, 2])
        self.assertEqual(table.possible[0]["colors"], [3])
        self.assertNotIn(3, table.possible[1]["colors"])
        apply(table, 1, 0)
        self.assertEqual(
            [c["order"] for c in table.view(0, {})["hands"][0]], [1, 2, 3, 4, 10]
        )
        self.assertEqual(table.clues, 7)
        self.assertEqual(table.discards, [{"order": 0, **card(3, 1)}])
        self.assertNotIn("rank", table.view(0, {})["hands"][0][-1])
        apply(table, 0, 5)
        self.assertEqual(table.stacks, [0, 0, 0, 0, 1])
        self.assertEqual(table.view(0, {})["hands"][1][-1]["rank"], 3)
        apply(table, 0, 2)
        self.assertEqual(table.last_action["action"], 6)
        self.assertEqual(
            [c["order"] for c in table.view(0, {})["hands"][0]], [1, 3, 4, 10]
        )
        self.assertEqual(table.view(0, {})["deck_size"], 0)

    def test_misplay_and_five(self):
        """A failed play costs a life and a successful five restores a clue."""
        # Put a green five in hand for the second turn.
        deck = deal()
        deck[6] = card(2, 4)
        table = Table(deck, [1, 0])
        table.clues = 7
        apply(table, 0, 0)
        self.assertTrue(table.last_action["failed"])
        self.assertEqual((table.strikes, table.clues, len(table.discards)), (1, 7, 1))
        table.stacks[2] = 4
        apply(table, 0, 6)
        self.assertEqual((table.stacks[2], table.clues), (5, 8))

    def test_legal_and_wire_encoding(self):
        """Keep original strings, avoid human-turn clue leaks and catch mismatches."""
        # At eight clues the opening player can only play or give a clue.
        table = game()
        raw = [wire(0, order) for order in range(5)]
        raw.extend([wire(2, 1, 3), wire(2, 1, 2), wire(3, 1, 1), wire(3, 1, 2)])
        legal = table.legal(raw)
        self.assertEqual(legal[14], wire(2, 1, 3))
        self.assertEqual(legal[15], wire(3, 1, 1))
        self.assertEqual(legal[8], wire(0, 3))
        self.assertNotIn(0, legal)
        self.assertIn(choose(table.view(0, legal)), legal)
        with self.assertRaises(ValueError):
            table.legal(raw[:-1])
        apply(table, 2, 1, 3)
        self.assertEqual(table.legal(raw), {})
        self.assertIsNone(choose(table.view(0, {})))
        apply(table, 1, 5)
        self.assertEqual(table.last_action["action"], 0)

    def test_cannot_swap_clue_target_and_still_match_the_legal_ids(self):
        """The server must give clues to the other seat."""
        # Leave every number unchanged, but redirect the blue clue to the policy.
        raw = [wire(0, order) for order in range(5)]
        raw.extend([wire(2, 0, 3), wire(2, 1, 2), wire(3, 1, 1), wire(3, 1, 2)])
        with self.assertRaisesRegex(ValueError, "Clue target"):
            game().legal(raw)
