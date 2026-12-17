"""Project accepted Hanabi Live actions into one seat's observations."""

import json

# Live uses R,Y,G,B,P. The model uses R,Y,G,W,B with W shown as purple.
LIVE_TO_MODEL = (0, 1, 2, 4, 3)


class Table:
    """Track the public state of one standard two-player game."""

    def __init__(self, deck: list[dict], seat: int):
        """Keep the deal private and use stable draw orders for physical cards."""
        # Insertion order keeps the oldest card first. Each key also gives its slot.
        self._deck = deck
        self.seat = seat
        self.hands = [{start + i: i for i in range(5)} for start in (0, 5)]
        self.next_order = 10
        self.turn = 0
        self.clues = 8
        self.strikes = 0
        self.stacks = [0] * 5
        self.discards = []
        self.last_action = None
        self.possible = [
            {"colors": list(range(5)), "ranks": list(range(5))} for _ in deck
        ]

    def available(self) -> set[int]:
        """List standard legal actions for the policy at this turn."""
        if self.turn % 2 != self.seat:
            # The human's legal clues would reveal the policy's hidden hand.
            return set()
        hand = self.hands[self.seat]
        expected = {5 + i for i in range(len(hand))}
        if self.clues < 8:
            expected.update(range(len(hand)))
        if self.clues:
            for order in self.hands[1 - self.seat]:
                card = self._deck[order]
                expected.update((10 + card["color"], 15 + card["rank"]))
        return expected

    def _action_id(self, move: dict, actor: int) -> int:
        """Translate a move using the acting hand before any removal."""
        # The server names a physical card. Models select its current slot.
        kind, target, value = move["type"], move["target"], move["value"]
        if kind in (0, 1):
            slot = self.hands[actor].get(target)
            if slot is None:
                raise ValueError("Card target is outside the acting hand")
            return slot + (5 if kind == 0 else 0)

        # Check the recipient before dropping the target from the model ID.
        if target != 1 - actor:
            raise ValueError("Clue target does not match the other seat")
        if kind == 2 and 0 <= value < 5:
            return 10 + LIVE_TO_MODEL[value]
        if kind == 3 and 1 <= value <= 5:
            return 14 + value
        raise ValueError("Unexpected Hanabi clue type or value")

    def legal(self, encoded: list[str]) -> dict[int, str]:
        """Keep the server's exact JSON strings and verify them against the deal."""
        if self.turn % 2 != self.seat:
            return {}
        # Keep the wire format intact so the server receives its original move.
        moves = {self._action_id(json.loads(s), self.seat): s for s in encoded}
        if self.available() != moves.keys() or len(moves) != len(encoded):
            raise ValueError(f"Legal moves disagree with the deal at turn {self.turn}")
        return moves

    def apply(self, move: dict) -> None:
        """Advance once using an action recorded by the server."""
        # A repeated or skipped turn would change the policy’s memory.
        if move["turn_index"] != self.turn:
            raise ValueError(f"Out-of-order action at turn {self.turn}")
        actor = self.turn % 2
        index = self._action_id(move, actor)
        event = {"actor": actor, "action": index}
        if index < 10:
            event.update(self._remove(actor, move["target"], index >= 5))
        else:
            event["touched"] = self._clue(1 - actor, index)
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

    def _clue(self, target: int, index: int) -> list[int]:
        """Apply both positive and negative information to the receiving hand."""
        # A clue fixes one attribute on every touched card and rules it out elsewhere.
        self.clues -= 1
        field, value = ("color", index - 10) if index < 15 else ("rank", index - 15)
        touched = []
        for order in self.hands[target]:
            if self._deck[order][field] == value:
                touched.append(order)
                self.possible[order][field + "s"] = [value]
            else:
                values = self.possible[order][field + "s"]
                self.possible[order][field + "s"] = [v for v in values if v != value]
        return touched

    def _card(self, seat: int, order: int) -> dict:
        """Only the other player's hand has visible identities."""
        # Everyone sees the clue history, but only the partner sees the face.
        visible = self._deck[order] if seat != self.seat else {}
        return {"order": order, **self.possible[order], **visible}

    def view(self, legal: dict[int, str] | set[int]) -> dict:
        """Return a JSON-ready view with no seed, draw pile or hidden identities."""
        # Send only public facts and the cards this seat is allowed to see.
        return {
            "turn": self.turn,
            "seat": self.seat,
            "active": self.turn % 2,
            "hands": [
                [self._card(i, order) for order in hand]
                for i, hand in enumerate(self.hands)
            ],
            "clues": self.clues,
            "strikes": self.strikes,
            "stacks": self.stacks,
            "discards": self.discards,
            "deck_size": len(self._deck) - self.next_order,
            "last_action": self.last_action,
            "legal_actions": sorted(legal),
        }
