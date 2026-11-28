import gzip
import hashlib
import importlib.util
import io
import json
import tarfile
import tempfile
import unittest
import zipfile
from unittest.mock import patch
from pathlib import Path


MODULE_PATH = Path(__file__).with_name("download-cores.py")
SPEC = importlib.util.spec_from_file_location("download_cores", MODULE_PATH)
download_cores = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(download_cores)


class CoreReleaseAssetTests(unittest.TestCase):
    def test_normalizes_hiddify_release_tag_for_semver(self):
        self.assertEqual(download_cores.normalized_version("v1.13.0.h5"), "1.13.0-h.5")

    def test_writes_local_component_versions(self):
        with tempfile.TemporaryDirectory() as directory:
            download_cores.write_component_manifest(
                directory,
                "1.2.3",
                "v25.1.0",
                {"sing-box": "1.13.0-h.5", "mihomo": "1.19.34"},
            )
            components = json.loads((Path(directory) / "components.json").read_text())
        self.assertEqual(components["helper"], "1.2.3")
        self.assertNotIn("extension", components)
        self.assertEqual(components["cores"]["sing-box"], "1.13.0-h.5")
        self.assertEqual(components["geo"]["geoip"], "25.1.0")

    def test_selects_hiddify_sing_box_asset(self):
        release = {
            "tag_name": "v1.13.0.h5",
            "assets": [
                {"name": "sing-box-1.13.0.h5-linux-amd64-glibc.tar.gz"},
                {
                    "name": "sing-box-1.13.0.h5-linux-amd64.tar.gz",
                    "browser_download_url": "https://example.invalid/sing-box.tar.gz",
                },
            ],
        }
        self.assertEqual(download_cores.REPOSITORIES["sing-box"], "hiddify/hiddify-sing-box")
        asset = download_cores.select_asset("sing-box", release, "linux", "amd64")
        self.assertEqual(asset["name"], "sing-box-1.13.0.h5-linux-amd64.tar.gz")

    def test_selects_baseline_mihomo_asset(self):
        release = {
            "tag_name": "v1.19.34",
            "assets": [
                {"name": "mihomo-linux-amd64-v3-v1.19.34.gz"},
                {
                    "name": "mihomo-linux-amd64-v1.19.34.gz",
                    "browser_download_url": "https://example.invalid/mihomo.gz",
                },
            ],
        }
        asset = download_cores.select_asset("mihomo", release, "linux", "amd64")
        self.assertEqual(asset["name"], "mihomo-linux-amd64-v1.19.34.gz")

    def test_selects_macos_and_windows_assets(self):
        release = {
            "tag_name": "v1.13.0.h5",
            "assets": [
                {"name": "sing-box-1.13.0.h5-darwin-arm64.tar.gz", "browser_download_url": "https://example.invalid/mac"},
                {"name": "sing-box-1.13.0.h5-windows-amd64.zip", "browser_download_url": "https://example.invalid/win"},
            ],
        }
        self.assertEqual(
            download_cores.select_asset("sing-box", release, "darwin", "arm64")["name"],
            "sing-box-1.13.0.h5-darwin-arm64.tar.gz",
        )
        self.assertEqual(
            download_cores.select_asset("sing-box", release, "windows", "amd64")["name"],
            "sing-box-1.13.0.h5-windows-amd64.zip",
        )

    def test_missing_platform_asset_fails_explicitly(self):
        with self.assertRaisesRegex(ValueError, "no asset"):
            download_cores.select_asset("sing-box", {"tag_name": "v1.0.0", "assets": []}, "windows", "amd64")

    def test_extracts_sing_box_from_tarball(self):
        contents = b"sing-box executable"
        stream = io.BytesIO()
        with tarfile.open(fileobj=stream, mode="w:gz") as archive:
            member = tarfile.TarInfo("sing-box-1.14.6/sing-box")
            member.size = len(contents)
            archive.addfile(member, io.BytesIO(contents))
        extracted = download_cores.archive_binary(stream.getvalue(), "sing-box", "linux", "sing-box.tar.gz")
        self.assertEqual(extracted, contents)

    def test_extracts_sing_box_from_windows_zip(self):
        contents = b"sing-box executable"
        stream = io.BytesIO()
        with zipfile.ZipFile(stream, "w") as archive:
            archive.writestr("sing-box-1.14.6-windows-amd64/sing-box.exe", contents)
        self.assertEqual(
            download_cores.archive_binary(stream.getvalue(), "sing-box", "windows", "sing-box.zip"),
            contents,
        )

    def test_extracts_mihomo_from_gzip_and_windows_zip(self):
        contents = b"mihomo executable"
        self.assertEqual(
            download_cores.archive_binary(gzip.compress(contents), "mihomo", "darwin", "mihomo.gz"),
            contents,
        )
        stream = io.BytesIO()
        with zipfile.ZipFile(stream, "w") as archive:
            archive.writestr("mihomo-windows-amd64.exe", contents)
        self.assertEqual(
            download_cores.archive_binary(stream.getvalue(), "mihomo", "windows", "mihomo.zip"),
            contents,
        )

    def test_download_checks_github_sha256_digest(self):
        contents = b"trusted release asset"
        digest = hashlib.sha256(contents).hexdigest()
        asset = {
            "name": "core.gz",
            "browser_download_url": "https://example.invalid/core.gz",
            "digest": f"sha256:{digest}",
        }
        with patch.object(download_cores.urllib.request, "urlopen", return_value=io.BytesIO(contents)):
            self.assertEqual(download_cores.download_asset(asset), contents)

        asset["digest"] = "sha256:" + ("0" * 64)
        with patch.object(download_cores.urllib.request, "urlopen", return_value=io.BytesIO(contents)):
            with self.assertRaisesRegex(ValueError, "digest mismatch"):
                download_cores.download_asset(asset)

    def test_download_retries_temporary_network_errors(self):
        contents = b"trusted release asset"
        digest = hashlib.sha256(contents).hexdigest()
        asset = {
            "name": "core.gz",
            "browser_download_url": "https://example.invalid/core.gz",
            "digest": f"sha256:{digest}",
        }
        with (
            patch.object(
                download_cores.urllib.request,
                "urlopen",
                side_effect=[download_cores.urllib.error.URLError("timeout"), io.BytesIO(contents)],
            ) as urlopen,
            patch.object(download_cores.time, "sleep"),
        ):
            self.assertEqual(download_cores.download_asset(asset), contents)
        self.assertEqual(urlopen.call_count, 2)


if __name__ == "__main__":
    unittest.main()
