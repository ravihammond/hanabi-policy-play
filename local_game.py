"""Start one isolated Hanabi Live stack and talk to its local game API."""

import json
import os
import secrets
import subprocess
from contextlib import contextmanager
from pathlib import Path
from urllib import error, request
from urllib.parse import urlsplit

ROOT = Path(__file__).resolve().parent


@contextmanager
def local_game():
    """Run one disposable Compose project on Docker-assigned loopback ports."""
    project = "policy-play-" + secrets.token_hex(5)
    token = secrets.token_hex(32)
    env = dict(
        os.environ,
        PLAY_DB_PASSWORD=secrets.token_hex(24),
        PLAY_SECRET=secrets.token_hex(64),
        PLAY_TOKEN=token,
    )

    def compose(*args: str, capture: bool = False, check: bool = True):
        """Always select this session's project, independent of the caller."""
        return subprocess.run(
            ["docker", "compose", "-p", project, "-f", "compose.yaml", *args],
            cwd=ROOT,
            env=env,
            check=check,
            text=True,
            stdout=subprocess.PIPE if capture else None,
        )

    def port(internal: int) -> int:
        """Read the port allocated by Docker, never a preexisting game port."""
        address = compose("port", "game", str(internal), capture=True).stdout.strip()
        host, number = address.rsplit(":", 1)
        if host != "127.0.0.1":
            raise RuntimeError(f"Unexpected binding for game port {internal}")
        return int(number)

    print(f"Starting {project}. The first build may take several minutes.", flush=True)
    compose("version", capture=True)
    try:
        compose("up", "--build", "--wait")
        yield GameAPI(port(80), port(8081), token)
    finally:
        if compose("down", "--rmi", "local", check=False).returncode:
            print(f"Could not stop Docker project {project}. Check docker compose ls.")


class GameAPI:
    """Keep the private control port and credentials out of the policy process."""

    def __init__(self, browser_port: int, control_port: int, token: str):
        """Configure the private client for one session."""
        self.browser_port = browser_port
        self.base = f"http://127.0.0.1:{control_port}/research"
        self.token = token
        self.http = request.build_opener(request.ProxyHandler({}))

    def _call(self, path: str, payload: dict | None = None) -> dict:
        """Send one local request and report server validation failures."""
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
        players = [
            {"roster_index": 0, "roster_player_id": "Human", "type": "human"},
            {"roster_index": 1, "roster_player_id": "Policy", "type": "bot"},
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
        self.session = f"/sessions/{created['game_id']}"
        path = urlsplit(created["join_links"]["Human"]).path
        if not path.startswith("/join/"):
            raise RuntimeError("Expected a human join link")
        return f"http://localhost:{self.browser_port}{path}"

    def status(self) -> dict:
        """Fetch authoritative actions and the current turn."""
        return self._call(self.session + "/status")

    def act(self, encoded: str, turn: int) -> dict:
        """Submit once and verify the accepted move before advancing the model."""
        status = self._call(
            self.session + "/bot-action",
            {
                "roster_player_id": "Policy",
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
