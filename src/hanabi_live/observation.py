"""Project accepted Hanabi Live actions into each seat's observations."""

import json

# Live uses R,Y,G,B,P. The model uses R,Y,G,W,B with W shown as purple.
LIVE_TO_MODEL = (0, 1, 2, 4, 3)


def hand_size(players: int) -> int:
    """Return the number of slots used throughout a standard game."""
    # Keep the original width even when a hand shrinks after the final draw.
    return 5 if players <= 3 else 4


def clue_bases(players: int, offset: int) -> tuple[int, int]:
    """Return the first color and rank IDs for a relative teammate."""
    # Clues follow plays and discards. The next seat has offset zero.
    color = 2 * hand_size(players) + 5 * offset
    return color, color + 5 * (players - 1)


class Table:
    """Track the public state of one game shared by all seats."""

    def __init__(self, deck: list[dict], seats: list[int]):
        """Keep the deal private and use stable draw orders for physical cards."""
        # Deal a full hand to each seat. The order-to-slot map keeps the oldest card first.
        self._deck = deck
        self.seats = seats
        self.players = len(seats)
        self.width = hand_size(self.players)
        self.next_order = self.width * self.players
        self.hands = [
            {start + i: i for i in range(self.width)}
            for start in range(0, self.next_order, self.width)
        ]
        self.turn = 0
        self.clues = 8
        self.strikes = 0
        self.stacks = [0] * 5
        self.discards = []
        self.last_action = None
        self.possible = [
            {"order": order, "colors": list(range(5)), "ranks": list(range(5))}
            for order in range(len(deck))
        ]

        # Teammates share all face-up hands. A move changes just one of them.
        self._visible = [self._visible_hand(seat) for seat in range(self.players)]

    def _visible_hand(self, seat: int) -> list[dict]:
        """Combine identities with public clue knowledge for other viewers."""
        # Keep the face separate from the clues the owner is allowed to see.
        return [
            {**self.possible[order], **self._deck[order]} for order in self.hands[seat]
        ]

    @property
    def active(self) -> int:
        """Return the physical seat that owns the current turn."""
        # The deal sets the seat order once. Turns always start at seat zero.
        return self.turn % self.players

    def available(self) -> dict[int, tuple[int, int, int]]:
        """Map model actions to legal (type, target, value) triples."""
        # Only an acting policy can see which clues are legal.
        actor = self.active
        if not self.seats[actor]:
            return {}
        moves = {}
        for order, slot in self.hands[actor].items():
            moves[self.width + slot] = (0, order, 0)
            if self.clues < 8:
                moves[slot] = (1, order, 0)

        # Each other seat has a block of five colors and a block of five ranks.
        if self.clues:
            for offset in range(self.players - 1):
                target = (actor + 1 + offset) % self.players
                color_base, rank_base = clue_bases(self.players, offset)
                for order in self.hands[target]:
                    card = self._deck[order]
                    color, rank = card["color"], card["rank"]
                    moves[color_base + color] = (2, target, LIVE_TO_MODEL[color])
                    moves[rank_base + rank] = (3, target, rank + 1)
        return moves

    def _action_id(self, move: dict, actor: int) -> int:
        """Translate a move using the acting hand before any removal."""
        # The server names a physical card. Models select its current slot.
        kind, target, value = move["type"], move["target"], move["value"]
        if kind in (0, 1):
            slot = self.hands[actor].get(target)
            if slot is None:
                raise ValueError("Card target is outside the acting hand")
            return slot + (self.width if kind == 0 else 0)

        # Clue IDs count teammates clockwise from the giver, wrapping at seat zero.
        if not 0 <= target < self.players or target == actor:
            raise ValueError("Clue target must be another seat")
        color, rank = clue_bases(self.players, (target - actor - 1) % self.players)
        if kind == 2 and 0 <= value < 5:
            return color + LIVE_TO_MODEL[value]
        if kind == 3 and 1 <= value <= 5:
            return rank + value - 1
        raise ValueError("Unexpected Hanabi clue type or value")

    def legal(self, encoded: list[str]) -> dict[int, str]:
        """Keep the server's exact JSON strings and verify them against the deal."""
        if not self.seats[self.active]:
            return {}

        # The server supplies compact JSON objects. Decode them in one pass,
        # keeping each original string for the eventual move submission.
        actor = self.active
        actions = json.loads("[" + ",".join(encoded) + "]")
        moves = {
            self._action_id(action, actor): raw
            for action, raw in zip(actions, encoded, strict=True)
        }
        if self.available().keys() != moves.keys() or len(moves) != len(encoded):
            raise ValueError(f"Legal moves disagree with the deal at turn {self.turn}")
        return moves

    def apply(self, move: dict) -> None:
        """Advance once using an action recorded by the server."""
        # A repeated or skipped turn would change the policy’s memory.
        if move["turn_index"] != self.turn:
            raise ValueError(f"Out-of-order action at turn {self.turn}")
        actor = self.active
        index = self._action_id(move, actor)
        event = {"actor": actor, "action": index}
        if move["type"] < 2:
            changed = actor
            event.update(self._remove(actor, move["target"], move["type"] == 0))
        else:
            changed = move["target"]
            event["touched"] = self._clue(changed, move["type"], move["value"])
        self._visible[changed] = self._visible_hand(changed)
        self.last_action = event
        self.turn += 1

    def _remove(self, actor: int, order: int, play: bool) -> dict:
        """Reveal the departing card and draw a replacement while cards remain."""
        # Close the gap left by this card before adding the newest draw.
        hand = self.hands[actor]
        del hand[order]
        for slot, remaining in enumerate(hand):
            hand[remaining] = slot

        # A failed play counts as a discard but costs a strike instead of earning a clue.
        card = self._deck[order]
        color, rank = card["color"], card["rank"]
        failed = play and self.stacks[color] != rank
        if play and not failed:
            self.stacks[color] += 1
            if rank == 4:
                self.clues = min(8, self.clues + 1)
        else:
            self.discards.append({"order": order, **card})
            if failed:
                self.strikes += 1
            else:
                self.clues += 1
        if self.next_order < len(self._deck):
            hand[self.next_order] = len(hand)
            self.next_order += 1
        return {"order": order, **card, "failed": failed}

    def _clue(self, target: int, kind: int, value: int) -> list[int]:
        """Apply both positive and negative information to the receiving hand."""
        # A clue fixes one attribute on every touched card and rules it out elsewhere.
        self.clues -= 1
        field, value = (
            ("color", LIVE_TO_MODEL[value]) if kind == 2 else ("rank", value - 1)
        )
        touched = []
        for order in self.hands[target]:
            if self._deck[order][field] == value:
                touched.append(order)
                self.possible[order][field + "s"] = [value]
            else:
                values = self.possible[order][field + "s"]
                self.possible[order][field + "s"] = [v for v in values if v != value]
        return touched

    def view(self, seat: int, legal: dict) -> dict:
        """Return a JSON-ready view with no seed, draw pile or hidden identities."""
        # Replace only the viewer's hand before giving the view to its adapter.
        hands = self._visible.copy()
        hands[seat] = [self.possible[order] for order in self.hands[seat]]
        return {
            "turn": self.turn,
            "seat": seat,
            "active": self.active,
            "hands": hands,
            "clues": self.clues,
            "strikes": self.strikes,
            "stacks": self.stacks,
            "discards": self.discards,
            "deck_size": len(self._deck) - self.next_order,
            "last_action": self.last_action,
            "legal_actions": sorted(legal) if seat == self.active else [],
        }
