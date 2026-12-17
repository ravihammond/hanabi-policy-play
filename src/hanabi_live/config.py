"""Select the policy and seed for a local game."""

import argparse
import math
import tomllib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def settings(args: argparse.Namespace) -> tuple:
    """Select a named policy and resolve its working directory beside the config."""
    # A local file selects the researcher's model without editing the shared demo.
    local = ROOT / "configs" / "play.local.toml"
    default = local if local.is_file() else ROOT / "configs" / "play.toml"
    config = (args.config or default).expanduser().resolve()
    data = tomllib.loads(config.read_text(encoding="utf-8"))
    name = args.policy or data["policy"]
    if name not in data["policies"]:
        raise ValueError(f"Choose a policy from {list(data['policies'])}")

    # The command is an argument list, so paths with spaces need no shell quoting.
    selected = data["policies"][name]
    command = selected["command"]
    if (
        not isinstance(command, list)
        or not command
        or not all(isinstance(word, str) and word for word in command)
    ):
        raise ValueError("command must be a nonempty list of strings")

    # Resolve paths alongside the selected file, even for a custom config.
    cwd = config.parent / Path(selected.get("cwd", ".")).expanduser()
    if not cwd.is_dir():
        raise ValueError(f"Policy directory does not exist: {cwd}")
    timeout = float(selected.get("timeout", 120))
    if not math.isfinite(timeout) or timeout <= 0:
        raise ValueError("timeout must be a positive number of seconds")
    seed = args.seed if args.seed is not None else data["seed"]
    return name, seed, command, cwd, timeout
