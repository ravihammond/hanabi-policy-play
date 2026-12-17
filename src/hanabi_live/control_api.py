"""Connect the players and verify moves against the local server."""

import json
from urllib import error, request
from urllib.parse import urlsplit

# Roster IDs stay stable when a seed shuffles their physical seats.
PLAYER_IDS = ("Human", "Policy", "Policy2", "Policy3", "Policy4")


class GameAPI:
    """Keep the private control port and credentials out of the policy process."""

    def __init__(self, browser_port: int, control_port: int, token: str):
        """Configure the private client for one session."""
        # The browser and launcher connect through separate loopback ports.
        self.browser_port = browser_port
        self.base = f"http://127.0.0.1:{control_port}/research"
        self.token = token
        self.http = request.build_opener(request.ProxyHandler({}))

    def _call(self, path: str, payload: dict | None = None) -> dict:
        """Send one local request and report server validation failures."""
        # Only the control listener receives the shared token.
        body = None if payload is None else json.dumps(payload).encode()
        headers = {
            "Authorization": f"Bearer {self.token}",
            "Content-Type": "application/json",
        }
        req = request.Request(self.base + path, body, headers)
        try:
            with self.http.open(req, timeout=10) as response:
                return json.load(response)
        except error.HTTPError as exc:
            raise RuntimeError(f"Game API {exc.code}: {exc.read().decode()}") from exc

    def create(self, seed: int, deck: list[dict], seats: list[int]) -> str:
        """Supply the full resolved layout and return only the human's join link."""
        # The roster stays fixed while the seed decides who goes first.
        players = [
            {
                "roster_index": i,
                "roster_player_id": PLAYER_IDS[i],
                "type": "human" if i == 0 else "bot",
            }
            for i in range(len(seats))
        ]
        created = self._call(
            "/single-game",
            {
                "mode": "single_game",
                "game": {"game_seed": seed, "identity_display": "show_display_names"},
                "roster_players": players,
                "seeded_initial_layout": {
                    "deck_order": deck,
                    "seat_order": seats,
                    "roster_player_to_seat_id": {
                        str(player): f"seat_{seat}" for seat, player in enumerate(seats)
                    },
                },
            },
        )
        if (
            created["seat_order"] != seats
            or created["game_seed"] != seed
            or created["layout_source"] != "payload"
        ):
            raise RuntimeError("Server did not confirm the requested layout")
        self.player_ids = [PLAYER_IDS[i] for i in seats]
        self.session = f"/sessions/{created['game_id']}"
        path = urlsplit(created["join_links"]["Human"]).path
        if not path.startswith("/join/"):
            raise RuntimeError("Expected a human join link")
        return f"http://localhost:{self.browser_port}{path}"

    def status(self) -> dict:
        """Fetch authoritative actions and the current turn."""
        # Poll the game we created, even if another game is running locally.
        return self._call(self.session + "/status")

    def act(self, encoded: str, turn: int) -> dict:
        """Submit once and verify the accepted move before advancing the model."""
        # A quick human may already have moved, so verify the exact turn.
        status = self._call(
            self.session + "/bot-action",
            {
                "roster_player_id": self.player_ids[turn % len(self.player_ids)],
                "action": encoded,
            },
        )
        actions = status["actions"]
        if len(actions) <= turn or actions[turn] != {
            "turn_index": turn,
            **json.loads(encoded),
        }:
            raise RuntimeError(f"Server did not confirm the policy move at turn {turn}")
        return status
