"""Exercise the installed launcher from a policy researcher's perspective."""

import subprocess
import unittest
from argparse import Namespace
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

from hanabi_live.config import settings


class LauncherTests(unittest.TestCase):
    """Use the same console command that a user runs in the checkout."""

    def test_default_demo_can_be_checked_without_docker(self):
        """A fresh checkout can try the bundled policy before starting Docker."""
        # Seed zero makes the policy open and the first legal rank clue is ones.
        check = subprocess.run(
            [
                "hanabi-live",
                "--config",
                "configs/play.toml",
                "--check",
                "--seed",
                "0",
                "--policy",
                "demo",
            ],
            capture_output=True,
            text=True,
            timeout=60,
        )
        self.assertEqual(check.returncode, 0, check.stderr)
        self.assertIn("Policy demo returned legal action 15 from seat 0", check.stdout)

    def test_config_precedence(self):
        """Load a single config, giving explicit flags the last word."""
        # Keep the user's local paths and commands out of the test.
        with TemporaryDirectory() as temp, patch("hanabi_live.config.ROOT", Path(temp)):
            folder = Path(temp) / "configs"
            folder.mkdir()
            default = folder / "play.toml"
            local = folder / "play.local.toml"
            config = 'policy = "demo"\nseed = 6\n[policies.demo]\ncommand = ["demo"]\n'
            default.write_text(config)
            args = Namespace(config=None, policy=None, seed=None)
            self.assertEqual(settings(args)[:2], ("demo", 6))

            # Adding a local file changes the default without editing the shared file.
            local.write_text(config.replace("demo", "trained").replace("6", "9"))
            self.assertEqual(settings(args)[:2], ("trained", 9))
            args.config = default
            args.seed = 0
            self.assertEqual(settings(args)[:2], ("demo", 0))
            args.policy = "trained"
            with self.assertRaisesRegex(ValueError, "Choose a policy"):
                settings(args)
