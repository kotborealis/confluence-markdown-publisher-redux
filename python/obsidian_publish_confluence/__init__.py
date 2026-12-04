"""Thin launcher for the packaged Go publisher."""

import os
from pathlib import Path
import subprocess
import sys


def main():
    """Run the bundled Go CLI with the current process arguments."""
    executable = (
        "obsidian-publish-confluence.exe"
        if os.name == "nt"
        else "obsidian-publish-confluence"
    )
    binary = Path(__file__).parent / "bin" / executable
    try:
        completed = subprocess.run([str(binary), *sys.argv[1:]], check=False)
    except OSError as error:
        print(f"Unable to run bundled obsidian-publish-confluence: {error}", file=sys.stderr)
        return 1
    return completed.returncode
