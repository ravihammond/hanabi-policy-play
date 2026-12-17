"""Seeded Hanabi deal for the local game server."""

import jax


def make_layout(
    seed: int, players: int = 2, *, human_seat: int | None = None
) -> tuple[list[dict[str, int]], list[int]]:
    """Build a standard 50-card deck and assign a roster index to each seat.

    Args:
        seed: Unsigned 32-bit game seed, independent of policy randomness.
        players: Total seats including the human.
        human_seat: Optional zero-based seat reserved for the human.

    Returns:
        The deck in draw order with zero-based JAXMARL colors (R,Y,G,W,B)
        and ranks, and the roster indices in physical seat order.
        Seat 0 receives the first hand and plays first.

    Raises:
        ValueError: The seed, player count or reserved seat is invalid.
    """
    if type(seed) is not int or not 0 <= seed < 2**32:
        raise ValueError("Game seed must be an integer from 0 to 4294967295.")

    if type(players) is not int or not 2 <= players <= 5:
        raise ValueError("Choose an integer from 2 to 5 for players.")

    if human_seat is not None and (
        type(human_seat) is not int or not 0 <= human_seat < players
    ):
        raise ValueError(f"human_seat must be an integer from 0 to {players - 1}.")

    # Match the JAXMARL reset split and JAX 0.4.33 permutation semantics.
    with jax.threefry_partitionable(False):
        key = jax.random.key(seed, impl="threefry2x32")
        seat_key, deck_key = jax.random.split(key)
        order = jax.random.permutation(deck_key, 50).tolist()
        seats = jax.random.permutation(seat_key, players).tolist()

    # Reserve the human seat first. Fill the rest in their seeded roster order.
    if human_seat is not None:
        seats = [player for player in seats if player != 0]
        seats.insert(human_seat, 0)

    # Each row of the unshuffled deck contains all five colors of one rank.
    ranks = (0, 0, 0, 1, 1, 2, 2, 3, 3, 4)
    deck = [{"color": i % 5, "rank": ranks[i // 5]} for i in order]
    return deck, seats
