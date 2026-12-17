"""A small example policy that uses only visible cards and literal clues."""

import json
import sys

from hanabi_live.observation import clue_bases, hand_size


def choose(view: dict) -> int | None:
    """Play guaranteed cards, discard spent cards and point out useful ones."""
    # Only the active seat chooses an action. Other seats can update their memory.
    seat = view["seat"]
    if seat != view["active"]:
        return None

    hands = view["hands"]
    players = len(hands)
    width = hand_size(players)
    legal = view["legal_actions"]
    stacks = view["stacks"]
    for slot, card in enumerate(hands[seat]):
        # At height h, the next playable rank is h in the zero-based protocol.
        # Clues only remove ranks, so the first and last remain the extremes.
        ranks = card["ranks"]
        heights = [stacks[color] for color in card["colors"]]
        lowest = min(heights)
        if ranks[0] == ranks[-1] == lowest == max(heights):
            return width + slot
        if ranks[-1] < lowest and slot in legal:
            return slot

    # Give priority to the next teammate who can play a visible card.
    if view["clues"]:
        for offset in range(players - 1):
            target = (seat + 1 + offset) % players
            for card in hands[target]:
                color, rank = card["color"], card["rank"]
                if rank == stacks[color]:
                    color_base, rank_base = clue_bases(players, offset)
                    if len(card["ranks"]) > 1:
                        return rank_base + rank
                    if len(card["colors"]) > 1:
                        return color_base + color

    # Prefer the oldest discard. At eight clues, give a legal clue instead.
    return 0 if 0 in legal else next(move for move in legal if move >= 2 * width)


if __name__ == "__main__":
    for line in sys.stdin:
        print(json.dumps({"action": choose(json.loads(line))}), flush=True)
