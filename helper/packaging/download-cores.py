#!/usr/bin/env python3
import gzip
import hashlib
import io
import json
import os
import pathlib
import re
import sys
import tarfile
import time
import urllib.error
import urllib.request
import zipfile


REPOSITORIES = {
    "sing-box": "hiddify/hiddify-sing-box",
    "mihomo": "MetaCubeX/mihomo",
}
SEMVER_PATTERN = re.compile(
    r"^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)"
    r"(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?"
    r"(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$"
)


def open_url(request, timeout):
    retryable_statuses = {408, 429, 500, 502, 503, 504}
    for attempt in range(4):
        try:
            return urllib.request.urlopen(request, timeout=timeout)
        except urllib.error.HTTPError as error:
            if error.code not in retryable_statuses or attempt == 3:
                raise
        except (urllib.error.URLError, TimeoutError):
            if attempt == 3:
                raise
        time.sleep(2**attempt)


def fetch_json(url):
    request = urllib.request.Request(
        url,
        headers={
            "Accept": "application/vnd.github+json",
            "User-Agent": "vless-eevee-packager",
        },
    )
    with open_url(request, timeout=30) as response:
        return json.load(response)


def expected_asset(core, release, platform, architecture):
    tag = release.get("tag_name", "")
    version = tag[1:] if tag.startswith("v") else tag
    if not version:
        raise ValueError(f"{core}: release has no version tag")
    if core == "sing-box":
        extension = ".zip" if platform == "windows" else ".tar.gz"
        return f"sing-box-{version}-{platform}-{architecture}{extension}"
    if core == "mihomo":
        extension = ".zip" if platform == "windows" else ".gz"
        return f"mihomo-{platform}-{architecture}-v{version}{extension}"
    raise ValueError(f"unsupported core: {core}")


def select_asset(core, release, platform, architecture):
    name = expected_asset(core, release, platform, architecture)
    for asset in release.get("assets", []):
        if asset.get("name") == name and asset.get("browser_download_url"):
            return asset
    raise ValueError(f"{core}: release has no asset {name}")


def download_asset(asset):
    request = urllib.request.Request(
        asset["browser_download_url"],
        headers={"User-Agent": "vless-eevee-packager"},
    )
    with open_url(request, timeout=120) as response:
        data = response.read()
    digest = asset.get("digest")
    if not digest or not digest.startswith("sha256:"):
        raise ValueError(f"{asset['name']}: GitHub release has no SHA-256 digest")
    actual = hashlib.sha256(data).hexdigest()
    expected = digest[len("sha256:"):]
    if actual != expected:
        raise ValueError(f"{asset['name']}: SHA-256 digest mismatch")
    return data


def archive_binary(data, core, platform, asset_name):
    executable = core + (".exe" if platform == "windows" else "")
    if core == "mihomo" and platform != "windows":
        return gzip.decompress(data)

    stream = io.BytesIO(data)
    if asset_name.endswith(".tar.gz"):
        with tarfile.open(fileobj=stream, mode="r:gz") as archive:
            for member in archive.getmembers():
                if member.isfile() and pathlib.PurePosixPath(member.name).name == executable:
                    file = archive.extractfile(member)
                    if file:
                        return file.read()
    elif asset_name.endswith(".zip"):
        with zipfile.ZipFile(stream) as archive:
            for member in archive.infolist():
                basename = pathlib.PurePosixPath(member.filename).name
                matches = basename == executable or (
                    core == "mihomo" and basename.startswith("mihomo-") and basename.endswith(".exe")
                )
                if matches and not member.is_dir():
                    return archive.read(member)
    raise ValueError(f"{asset_name}: executable {executable} not found in archive")


def normalized_version(tag):
    version = tag[1:] if tag.startswith("v") else tag
    match = SEMVER_PATTERN.fullmatch(version)
    if not match:
        version = re.sub(r"\.h([0-9]+)$", r"-h.\1", version)
        match = SEMVER_PATTERN.fullmatch(version)
    if not match:
        raise ValueError(f"invalid component version: {tag}")
    for identifier in (match.group(4) or "").split("."):
        if identifier.isdigit() and len(identifier) > 1 and identifier.startswith("0"):
            raise ValueError(f"invalid component version: {tag}")
    return version


def write_component_manifest(destination, helper_version, xray_version, core_versions):
    components = {
        "helper": normalized_version(helper_version),
        "cores": {
            "xray": normalized_version(xray_version),
            "sing-box": core_versions["sing-box"],
            "mihomo": core_versions["mihomo"],
        },
        "geo": {
            "geoip": normalized_version(xray_version),
            "geosite": normalized_version(xray_version),
        },
    }
    (pathlib.Path(destination) / "components.json").write_text(
        json.dumps(components, indent=2) + "\n", encoding="utf-8"
    )


def download_cores(platform, architecture, destination, helper_version=None, extension_version=None, xray_version=None):
    if platform not in ("linux", "darwin", "windows"):
        raise ValueError(f"unsupported platform: {platform}")
    if architecture not in ("amd64", "arm64"):
        raise ValueError(f"unsupported architecture: {architecture}")

    destination = pathlib.Path(destination)
    destination.mkdir(parents=True, exist_ok=True)
    core_versions = {}
    for core, repository in REPOSITORIES.items():
        release = fetch_json(f"https://api.github.com/repos/{repository}/releases/latest")
        core_versions[core] = normalized_version(release.get("tag_name", ""))
        asset = select_asset(core, release, platform, architecture)
        binary = archive_binary(download_asset(asset), core, platform, asset["name"])
        if not binary:
            raise ValueError(f"{asset['name']}: downloaded executable is empty")
        path = destination / (core + (".exe" if platform == "windows" else ""))
        temporary = path.with_suffix(path.suffix + ".tmp")
        temporary.write_bytes(binary)
        os.chmod(temporary, 0o755)
        temporary.replace(path)
        print(f"Installed {core} from {asset['name']}")
    supplied_versions = (helper_version, extension_version, xray_version)
    if any(supplied_versions) and not all(supplied_versions):
        raise ValueError("helper, extension, and Xray versions must be provided together")
    if all(supplied_versions):
        normalized_version(extension_version)
        write_component_manifest(destination, helper_version, xray_version, core_versions)


def main(argv):
    import argparse

    parser = argparse.ArgumentParser(
        usage="download-cores.py <linux|darwin|windows> <amd64|arm64> <destination> "
        "[--helper-version VERSION --extension-version VERSION --xray-version VERSION]"
    )
    parser.add_argument("platform", choices=("linux", "darwin", "windows"))
    parser.add_argument("architecture", choices=("amd64", "arm64"))
    parser.add_argument("destination")
    parser.add_argument("--helper-version")
    parser.add_argument("--extension-version")
    parser.add_argument("--xray-version")
    try:
        options = parser.parse_args(argv[1:])
        download_cores(
            options.platform, options.architecture, options.destination,
            options.helper_version, options.extension_version, options.xray_version,
        )
    except Exception as error:
        raise SystemExit(f"Could not download proxy cores: {error}") from error


if __name__ == "__main__":
    main(sys.argv)
