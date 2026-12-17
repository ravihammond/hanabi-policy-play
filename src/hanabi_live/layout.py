"""Seeded two-player Hanabi deal for the local game server."""

import jax


def make_layout(seed: int) -> tuple[list[dict[str, int]], list[int]]:
    """Build a standard 50-card deck and assign a roster index to each seat.

    Args:
        seed: Unsigned 32-bit game seed, independent of policy randomness.

    Returns:
        The deck in draw order with zero-based JAXMARL colors (R,Y,G,W,B)
        and ranks, and the roster indices for seats 0 and 1, respectively.
        Seat 0 receives the first five cards and plays first.

    Raises:
        ValueError: The seed is outside the supported range or type.
    """
    if type(seed) is not int or not 0 <= seed < 2**32:
        raise ValueError("Game seed must be an integer from 0 to 4294967295.")

    # Match the JAXMARL reset split and JAX 0.4.33 permutation semantics.
    with jax.threefry_partitionable(False):
        key = jax.random.key(seed, impl="threefry2x32")
        seat_key, deck_key = jax.random.split(key)
        order = jax.random.permutation(deck_key, 50).tolist()
        seats = jax.random.permutation(seat_key, 2).tolist()

    # Each row of the unshuffled deck contains all five colors of one rank.
    ranks = (0, 0, 0, 1, 1, 2, 2, 3, 3, 4)
    deck = [{"color": i % 5, "rank": ranks[i // 5]} for i in order]
    return deck, seats
