#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "Usage: $0 [--corrupt-hash] <portable-archive> <version> <output-directory>" >&2
  exit 2
}

corrupt_hash=0
arguments=()
while (($#)); do
  case "$1" in
    --corrupt-hash)
      corrupt_hash=1
      shift
      ;;
    --)
      shift
      arguments+=("$@")
      break
      ;;
    -*)
      echo "Unknown option: $1" >&2
      usage
      ;;
    *)
      arguments+=("$1")
      shift
      ;;
  esac
done

[[ ${#arguments[@]} -eq 3 ]] || usage
archive_input=${arguments[0]}
version=${arguments[1]}
output_directory=${arguments[2]}
[[ -f "$archive_input" ]] || { echo "Portable archive not found: $archive_input" >&2; exit 2; }
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+([+-][0-9A-Za-z.-]+)?$ ]] || {
  echo "Version must be a semantic version such as 9.9.9" >&2
  exit 2
}

archive_input=$(cd "$(dirname "$archive_input")" && pwd)/$(basename "$archive_input")
archive_name=$(basename "$archive_input")
case "$archive_name" in
  vless-eevee.linux.amd64.portable.tar.gz|\
  vless-eevee.linux.arm64.portable.tar.gz|\
  vless-eevee.macos.x64.portable.tar.gz|\
  vless-eevee.macos.arm64.portable.tar.gz|\
  vless-eevee.windows.x64.portable.zip) ;;
  *)
    echo "Unrecognized portable archive name: $archive_name" >&2
    exit 2
    ;;
esac

mkdir -p "$output_directory"
output_directory=$(cd "$output_directory" && pwd)
if [[ "$archive_input" == "$output_directory/$archive_name" ]]; then
  echo "Output directory must differ from the input archive directory" >&2
  exit 2
fi

temporary_directory=$(mktemp -d)
trap 'rm -rf "$temporary_directory"' EXIT
temporary_archive="$temporary_directory/$archive_name"
manifest_path="$output_directory/manifest.json"
checksums_path="$output_directory/checksums.txt"

python3 - "$archive_input" "$temporary_archive" "$version" <<'PY'
import copy
import io
import json
import pathlib
import sys
import tarfile
import zipfile

source, destination, version = sys.argv[1:]
components = None
archive_names = set()

def safe_name(name):
    path = pathlib.PurePosixPath(name)
    if path.is_absolute() or any(part == ".." for part in path.parts):
        raise SystemExit(f"unsafe archive path: {name}")
    return "/".join(part for part in path.parts if part not in ("", "."))

def update_file(name, data):
    global components
    archive_names.add(name)
    if name == "components.json":
        components = json.loads(data)
        components["helper"] = version
        components.pop("extension", None)
        return (json.dumps(components, indent=2, ensure_ascii=False) + "\n").encode()
    if name == "extension/manifest.json":
        manifest = json.loads(data)
        manifest["version"] = version
        return (json.dumps(manifest, indent=2, ensure_ascii=False) + "\n").encode()
    return data

if source.endswith(".zip"):
    with zipfile.ZipFile(source, "r") as original, zipfile.ZipFile(destination, "w", zipfile.ZIP_DEFLATED) as output:
        for info in original.infolist():
            name = safe_name(info.filename)
            if not name or info.is_dir():
                output.writestr(copy.copy(info), b"")
                continue
            data = update_file(name, original.read(info))
            output.writestr(copy.copy(info), data)
else:
    with tarfile.open(source, "r:gz") as original, tarfile.open(destination, "w:gz") as output:
        for member in original.getmembers():
            name = safe_name(member.name)
            if not name:
                continue
            if member.isdir():
                output.addfile(member)
                continue
            if not member.isfile():
                raise SystemExit(f"unsupported archive entry: {member.name}")
            stream = original.extractfile(member)
            if stream is None:
                raise SystemExit(f"could not read archive entry: {member.name}")
            data = update_file(name, stream.read())
            updated = copy.copy(member)
            updated.size = len(data)
            output.addfile(updated, io.BytesIO(data))

if components is None:
    raise SystemExit("portable archive must contain components.json")
if "extension/manifest.json" not in archive_names:
    raise SystemExit("portable archive must contain extension/manifest.json")
release_components = dict(components)
release_components["extension"] = version
release_manifest = {"version": version, "components": release_components}
with open(destination + ".manifest.json", "w", encoding="utf-8") as file:
    json.dump(release_manifest, file, indent=2, ensure_ascii=False)
    file.write("\n")
PY

cp "$temporary_archive" "$output_directory/$archive_name"
cp "$temporary_archive.manifest.json" "$manifest_path"
python3 - "$output_directory/$archive_name" "$manifest_path" "$checksums_path" "$archive_name" "$corrupt_hash" <<'PY'
import hashlib
import sys

archive, manifest, output, archive_name, corrupt = sys.argv[1:]
def digest(path):
    value = hashlib.sha256()
    with open(path, "rb") as file:
        for chunk in iter(lambda: file.read(1024 * 1024), b""):
            value.update(chunk)
    return value.hexdigest()

archive_hash = digest(archive)
if corrupt == "1":
    archive_hash = ("0" if archive_hash[0] != "0" else "1") + archive_hash[1:]
with open(output, "w", encoding="ascii", newline="\n") as file:
    file.write(f"{digest(manifest)}  manifest.json\n")
    file.write(f"{archive_hash}  {archive_name}\n")
PY

echo "Created test release in $output_directory"
