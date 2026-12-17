"""Start and stop an isolated Hanabi Live game."""

import os
import secrets
import subprocess
from contextlib import contextmanager

from hanabi_live.config import ROOT
from hanabi_live.control_api import GameAPI


@contextmanager
def local_game():
    """Run one disposable Compose project on Docker-assigned loopback ports."""
    # Compose uses the random name to separate containers, cookies and networks.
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
        # Reuse these values for startup, port discovery and shutdown.
        return subprocess.run(
            ["docker", "compose", "-p", project, "-f", "docker-compose.yml", *args],
            cwd=ROOT,
            env=env,
            check=check,
            text=True,
            stdout=subprocess.PIPE if capture else None,
        )

    def port(internal: int) -> int:
        """Read the port allocated by Docker, never a preexisting game port."""
        # Fail closed if a future Compose change exposes a port publicly.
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
