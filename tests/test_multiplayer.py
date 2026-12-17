"""Verify the public view for each teammate at larger tables."""

import unittest

from hanabi_live.demo import choose
from hanabi_live.observation import Table


class MultiplayerTests(unittest.TestCase):
    """Check fixed examples of the multiplayer action and observation protocol."""

    def test_five_player_hand_visibility(self):
        """A single deal must hide a different hand from each policy."""
        # Seat three belongs to the human. Everyone sees the same physical orders.
        deck = [{"color": i % 5, "rank": i // 10} for i in range(50)]
        table = Table(deck, [2, 3, 1, 0, 4])
        legal = table.available()
        for seat in (0, 1, 2, 4):
            view = table.view(seat, legal)
            self.assertEqual(view["deck_size"], 30)
            self.assertEqual(view["seat"], seat)
            self.assertEqual(view["active"], 0)
            self.assertEqual(bool(view["legal_actions"]), seat == 0)
            for other, hand in enumerate(view["hands"]):
                self.assertEqual(len(hand), 4)
                for card in hand:
                    self.assertEqual("color" in card, seat != other)
                    self.assertEqual("rank" in card, seat != other)
            self.assertEqual(
                [card["order"] for card in view["hands"][4]], [16, 17, 18, 19]
            )

    def test_clues_wrap_past_the_last_seat(self):
        """Keep identical clues to distinct people separate, including wraparound."""
        # Every hand has blue ones. The last recipient has the fourth clue block.
        deck = [{"color": 4, "rank": 0} for _ in range(50)]
        table = Table(deck, [2, 3, 1, 0, 4])
        self.assertEqual(
            set(table.available()), {4, 5, 6, 7, 12, 17, 22, 27, 28, 33, 38, 43}
        )
        table.apply(dict(turn_index=0, type=3, target=4, value=1))
        self.assertEqual(
            table.last_action, {"actor": 0, "action": 43, "touched": [16, 17, 18, 19]}
        )
        table.apply(dict(turn_index=1, type=2, target=0, value=3))
        self.assertEqual(
            table.last_action, {"actor": 1, "action": 27, "touched": [0, 1, 2, 3]}
        )
        hands = table.view(2, table.available())["hands"]
        self.assertEqual(hands[0][0]["colors"], [4])
        self.assertEqual(hands[4][0]["ranks"], [0])
        self.assertEqual(hands[1][0]["ranks"], [0, 1, 2, 3, 4])

    def test_four_player_demo_points_to_a_later_teammate(self):
        """Find a playable card at the correct offset using four-card hands."""
        # Only the last teammate has a one. The other two have twos.
        deck = [{"color": 0, "rank": 1} for _ in range(17)]
        deck[15]["rank"] = 0
        table = Table(deck, [1, 0, 2, 3])
        self.assertEqual(choose(table.view(0, table.available())), 33)
        table.apply(dict(turn_index=0, type=3, target=3, value=1))
        table.apply(dict(turn_index=1, type=1, target=4, value=0))
        table.apply(dict(turn_index=2, type=2, target=3, value=0))
        self.assertEqual(choose(table.view(3, table.available())), 7)
        table.apply(dict(turn_index=3, type=0, target=15, value=0))
        self.assertEqual(table.last_action["action"], 7)
        self.assertEqual(table.active, 0)
        hands = table.view(0, {})["hands"]
        self.assertEqual([c["order"] for c in hands[1]], [5, 6, 7, 16])
        self.assertEqual(len(hands[3]), 3)
