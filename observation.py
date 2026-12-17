"""Project accepted Hanabi Live actions into one seat's observations."""

import json

# Live uses R,Y,G,B,P. The model uses R,Y,G,W,B with W shown as purple.
LIVE_TO_MODEL = (0, 1, 2, 4, 3)


def action_id(move: dict, hand: list[int]) -> int:
    """Translate a server move using the acting hand before any removal."""
    kind = move["type"]
    if kind in (0, 1):
        return hand.index(move["target"]) + (5 if kind == 0 else 0)
    if kind == 2:
        return 10 + LIVE_TO_MODEL[move["value"]]
    if kind == 3:
        return 15 + move["value"] - 1
    raise ValueError(f"Unexpected Hanabi action type {kind}")


class Table:
    """Track the public state of one standard two-player game."""

    def __init__(self, deck: list[dict], seat: int):
        """Keep the deal private and use stable draw orders for physical cards."""
        self._deck = deck
        self.seat = seat
        self.hands = [list(range(5)), list(range(5, 10))]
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

    def legal(self, encoded: list[str]) -> dict[int, str]:
        """Keep the server's exact JSON strings and verify them against the deal."""
        if self.turn % 2 != self.seat:
            return {}
        hand = self.hands[self.seat]
        moves = {action_id(json.loads(s), hand): s for s in encoded}
        if self.available() != moves.keys() or len(moves) != len(encoded):
            raise ValueError(f"Legal moves disagree with the deal at turn {self.turn}")
        return moves

    def apply(self, move: dict) -> None:
        """Advance once using an action recorded by the server."""
        if move["turn_index"] != self.turn:
            raise ValueError(f"Out-of-order action at turn {self.turn}")
        actor = self.turn % 2
        index = action_id(move, self.hands[actor])
        event = {"actor": actor, "action": index}
        if index < 10:
            event.update(self._remove(actor, move["target"], index >= 5))
        else:
            if move["target"] != 1 - actor:
                raise ValueError("Clue target does not match the other seat")
            event["touched"] = self._clue(1 - actor, index)
        self.last_action = event
        self.turn += 1

    def _remove(self, actor: int, order: int, play: bool) -> dict:
        """Reveal the departing card and draw a replacement while cards remain."""
        self.hands[actor].remove(order)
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
            self.hands[actor].append(self.next_order)
            self.next_order += 1
        return {"order": order, **card, "failed": failed}

    def _clue(self, target: int, index: int) -> list[int]:
        """Apply both positive and negative information to the receiving hand."""
        self.clues -= 1
        field, value = ("color", index - 10) if index < 15 else ("rank", index - 15)
        touched = []
        for order in self.hands[target]:
            if self._deck[order][field] == value:
                touched.append(order)
                self.possible[order][field + "s"] = [value]
            else:
                values = self.possible[order][field + "s"]
                if value in values:
                    values.remove(value)
        return touched

    def _card(self, seat: int, order: int) -> dict:
        """Only the other player's hand has visible identities."""
        visible = self._deck[order] if seat != self.seat else {}
        return {"order": order, **self.possible[order], **visible}

    def view(self, legal: dict[int, str] | set[int]) -> dict:
        """Return a JSON-ready view with no seed, draw pile or hidden identities."""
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
