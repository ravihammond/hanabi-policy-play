"""A small example policy that uses only visible cards and literal clues."""

import json
import sys


def choose(view: dict) -> int | None:
    """Play guaranteed cards, discard spent cards and point out useful ones."""
    seat = view["seat"]
    if seat != view["active"]:
        return None

    legal = view["legal_actions"]
    stacks = view["stacks"]
    for slot, card in enumerate(view["hands"][seat]):
        # At height h, the next playable rank is h in the zero-based protocol.
        # Clues only remove ranks, so the first and last remain the extremes.
        ranks = card["ranks"]
        heights = [stacks[color] for color in card["colors"]]
        lowest = min(heights)
        if ranks[0] == ranks[-1] == lowest == max(heights):
            return 5 + slot
        if ranks[-1] < lowest and slot in legal:
            return slot

    for card in view["hands"][1 - seat]:
        color, rank = card["color"], card["rank"]
        if rank == stacks[color] and view["clues"]:
            if len(card["ranks"]) > 1:
                return 15 + rank
            if len(card["colors"]) > 1:
                return 10 + color

    # Prefer the oldest discard. At eight clues, give a legal clue instead.
    return 0 if 0 in legal else next(move for move in legal if move >= 10)


if __name__ == "__main__":
    for line in sys.stdin:
        print(json.dumps({"action": choose(json.loads(line))}), flush=True)
