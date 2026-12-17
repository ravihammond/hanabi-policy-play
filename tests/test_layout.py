"""Regression checks for the two-player JAXMARL deal."""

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
