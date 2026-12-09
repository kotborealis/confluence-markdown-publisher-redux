"""Build a thin Python wheel around the prebuilt Go CLI."""

import os
import shutil
import stat
from pathlib import Path

from setuptools import find_packages, setup
from setuptools.dist import Distribution
from setuptools.command.build_py import build_py
from setuptools.command.bdist_wheel import bdist_wheel


PLATFORM_TAGS = {
    "manylinux_2_17_x86_64",
    "macosx_13_0_x86_64",
    "macosx_13_0_arm64",
    "win_amd64",
}


class BinaryDistribution(Distribution):
    """Tell setuptools that this package contains a native executable."""

    def has_ext_modules(self):
        return True


def build_inputs():
    """Return and validate the release wheel's required environment inputs."""
    missing = [name for name in ("OPC_BINARY", "OPC_VERSION", "OPC_PLATFORM_TAG") if not os.environ.get(name)]
    if missing:
        raise RuntimeError(
            "wheel builds require " + ", ".join(missing) +
            "; set OPC_BINARY (absolute prebuilt Go CLI path), OPC_VERSION, "
            "and OPC_PLATFORM_TAG"
        )

    binary = Path(os.environ["OPC_BINARY"])
    if not binary.is_absolute():
        raise RuntimeError(f"OPC_BINARY must be an absolute path, got: {binary}")
    if not binary.is_file():
        raise RuntimeError(f"OPC_BINARY does not exist or is not a file: {binary}")

    platform_tag = os.environ["OPC_PLATFORM_TAG"]
    if platform_tag not in PLATFORM_TAGS:
        raise RuntimeError(
            f"unsupported OPC_PLATFORM_TAG {platform_tag!r}; expected one of "
            f"{', '.join(sorted(PLATFORM_TAGS))}"
        )
    return binary, platform_tag


class build_py_with_binary(build_py):
    """Stage the matching prebuilt Go executable inside the Python package."""

    def run(self):
        super().run()
        binary, platform_tag = build_inputs()
        executable_name = (
            "obsidian-publish-confluence.exe"
            if platform_tag == "win_amd64"
            else "obsidian-publish-confluence"
        )
        destination = Path(self.build_lib) / "obsidian_publish_confluence" / "bin" / executable_name
        # A local user may build wheels for multiple targets from the same
        # checkout. Remove any previous target's binary before staging this one.
        shutil.rmtree(destination.parent, ignore_errors=True)
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(binary, destination)
        if platform_tag != "win_amd64":
            # copy2 preserves the Unix executable bits from the release binary.
            destination.chmod(stat.S_IMODE(binary.stat().st_mode))

    def get_outputs(self, include_bytecode=1):
        outputs = super().get_outputs(include_bytecode)
        _, platform_tag = build_inputs()
        executable_name = (
            "obsidian-publish-confluence.exe"
            if platform_tag == "win_amd64"
            else "obsidian-publish-confluence"
        )
        binary_output = str(
            Path(self.build_lib) / "obsidian_publish_confluence" / "bin" / executable_name
        )
        if binary_output not in outputs:
            outputs.append(binary_output)
        return outputs


class bdist_wheel_with_platform(bdist_wheel):
    """Mark the wheel platform-specific and use the explicit release tag.

    The Go executable is native code, so a universal/pure-Python wheel tag would
    incorrectly allow pip to install it on an incompatible operating system or
    architecture.
    """

    root_is_pure = False

    def finalize_options(self):
        super().finalize_options()
        # bdist_wheel derives this from the distribution and overwrites the
        # class default during finalization.
        self.root_is_pure = False

    def get_tag(self):
        _, platform_tag = build_inputs()
        return "py3", "none", platform_tag


setup(
    name="obsidian-publish-confluence",
    version=os.environ.get("OPC_VERSION", "0.0.0"),
    description="Publish Obsidian-flavored Markdown to Confluence using the Go CLI",
    long_description=Path("README-CLI.md").read_text(encoding="utf-8"),
    long_description_content_type="text/markdown",
    license="WTFPL",
    license_files=("LICENSE",),
    python_requires=">=3.10",
    package_dir={"": "python"},
    packages=find_packages("python"),
    package_data={"obsidian_publish_confluence": ["bin/*"]},
    include_package_data=True,
    entry_points={
        "console_scripts": [
            "obsidian-publish-confluence=obsidian_publish_confluence:main",
        ]
    },
    cmdclass={
        "build_py": build_py_with_binary,
        "bdist_wheel": bdist_wheel_with_platform,
    },
    # This is intentionally a wheel-only distribution: no Python publisher is
    # included, and release automation builds only the wheel artifact.
    zip_safe=False,
    distclass=BinaryDistribution,
)
