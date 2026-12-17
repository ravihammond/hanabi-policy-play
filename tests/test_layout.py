"""Regression checks for the JAXMARL deal."""

import unittest

from hanabi_live.layout import make_layout


class LayoutTest(unittest.TestCase):
    def test_seed_zero(self):
        """Match an independent JAXMARL reset, including the undealt cards."""
        deck, seats = make_layout(0)
        self.assertEqual(seats, [1, 0])
        # Each pair is the zero-based color followed by the zero-based rank.
        pairs = (
            "32 24 23 20 11 02 40 20 03 33 "
            "32 31 10 41 12 42 13 03 22 42 "
            "44 13 04 30 01 20 41 00 01 30 "
            "40 43 21 00 00 10 23 02 11 12 "
            "10 31 34 22 30 33 14 43 40 21"
        )
        expected = [{"color": int(c), "rank": int(r)} for c, r in pairs.split()]
        self.assertEqual(deck, expected)

    def test_largest_seed(self):
        """Keep the high bit and test the opposite seat assignment."""
        # The last valid seed must keep the human in the opening seat.
        deck, seats = make_layout(2**32 - 1)
        self.assertEqual(seats, [0, 1])
        self.assertEqual(deck[0], {"color": 2, "rank": 1})

    def test_invalid_seeds(self):
        """Reject values that would silently alias a valid seed."""
        # Booleans are integers in Python but are not valid game seeds.
        for seed in (-1, 2**32, True, 1.5, "1"):
            with self.subTest(seed=seed), self.assertRaises(ValueError):
                make_layout(seed)

    def test_seed_zero_for_each_table_size(self):
        """Match the independently dealt JAXMARL roster at each table size."""
        # The player count changes the seat shuffle but preserves the draw order.
        expected_deck, _ = make_layout(0)
        for players, seats in ((3, [0, 1, 2]), (4, [3, 0, 1, 2]), (5, [2, 3, 1, 0, 4])):
            with self.subTest(players=players):
                self.assertEqual(make_layout(0, players), (expected_deck, seats))

    def test_unsupported_player_counts(self):
        """Reject unsupported table sizes before dealing any cards."""
        # TOML also permits floats and booleans. Neither represents a seat count.
        for players in (1, 6, 3.0, False, "4"):
            with (
                self.subTest(players=players),
                self.assertRaisesRegex(ValueError, "players"),
            ):
                make_layout(0, players)

    def test_required_human_seat_preserves_the_seeded_bot_order(self):
        """The human can open a five-player game without changing the deal."""
        # Seed zero naturally assigns [2, 3, 1, 0, 4]. Reserve seat zero for the human.
        deck, _ = make_layout(0, 5)
        self.assertEqual(make_layout(0, 5, human_seat=0), (deck, [0, 2, 3, 1, 4]))
        for invalid in (-1, 5, True):
            with self.assertRaisesRegex(ValueError, "human_seat"):
                make_layout(0, 5, human_seat=invalid)
