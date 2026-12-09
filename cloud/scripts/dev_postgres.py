"""Prepare the test-only PostgreSQL runtime and Cloud's private data directory."""
import errno
import hashlib
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tempfile
import zipfile

VERSION = "17.12.0"
# SHA-256 of the published Zonky artifacts in Maven Central.
CHECKSUMS = {
    "darwin-arm64v8": "31fcf0b329fa909e050c1bc615bdb0fd6180add1043c2612f5acd5a086449c0b",
    "darwin-amd64": "aa639f96ffc1358a6191364835d93a8739289cee01d95ff1eab54ffe365625a8",
    "linux-arm64v8": "b1b880df7027b711852b6fb64d8ceb4d149e1d02bc5fc7665b6af881c64d0fdc",
    "linux-amd64": "7a8951dc117490f2d4161600836c8b1055306aff86e0a472aad55457651e5cbd",
}


def publish(directory, destination):
    # Both paths are on the same filesystem. A concurrent launch may finish first.
    try:
        directory.rename(destination)
    except OSError as error:
        if error.errno not in (errno.EEXIST, errno.ENOTEMPTY):
            raise


def runtime(cache):
    arch = {"arm64": "arm64v8", "aarch64": "arm64v8", "x86_64": "amd64"}.get(platform.machine())
    target = f"{platform.system().lower()}-{arch}"
    if target not in CHECKSUMS:
        sys.exit(f"Unsupported development PostgreSQL platform: {platform.system()} {platform.machine()}")
    dest = cache / VERSION / target
    if not (dest / "bin/pg_ctl").is_file():
        dest.parent.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=dest.parent) as work:
            work = Path(work)
            name = f"embedded-postgres-binaries-{target}"
            url = f"https://repo.maven.apache.org/maven2/io/zonky/test/postgres/{name}/{VERSION}/{name}-{VERSION}.jar"
            jar = work / "postgres.jar"
            print(f"Downloading development PostgreSQL {VERSION} ({target})", file=sys.stderr)
            subprocess.run(["curl", "-fsSL", "--retry", "2", "-o", jar, url], check=True)
            with jar.open("rb") as stream:
                digest = hashlib.sha256()
                for block in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(block)
            if digest.hexdigest() != CHECKSUMS[target]:
                sys.exit("Development PostgreSQL download failed its SHA-256 check")
            unpacked = work / "runtime"
            unpacked.mkdir()
            with zipfile.ZipFile(jar) as archive:
                payload, = (n for n in archive.namelist() if n.endswith(".txz"))
                with archive.open(payload) as src, (work / "postgres.txz").open("wb") as dst:
                    shutil.copyfileobj(src, dst)
            subprocess.run(["tar", "-xJf", work / "postgres.txz", "-C", unpacked], check=True)
            publish(unpacked, dest)
    return dest / "bin"


def prepare_cluster(binaries, data):
    if not data.exists():
        print(f"Initializing development database at {data}", file=sys.stderr)
        with tempfile.TemporaryDirectory(dir=data.parent) as tmp:
            cluster = Path(tmp) / "data"
            subprocess.run([binaries / "initdb", "-D", cluster, "--username=space_dev", "--encoding=UTF8",
                            "--locale=C", "--auth-local=trust", "--auth-host=reject"], stdout=subprocess.DEVNULL, check=True)
            # These test bundles contain server tools only. Bootstrap the database before publishing it.
            single = [binaries / "postgres", "--single", "-D", cluster]
            subprocess.run([*single, "postgres"], input=b"CREATE DATABASE space_test;\n", stdout=subprocess.DEVNULL, check=True)
            subprocess.run([*single, "space_test"], input=b"", stdout=subprocess.DEVNULL, check=True)
            publish(cluster, data)
    version_file = data / "PG_VERSION"
    if not version_file.is_file() or version_file.read_text().strip() != VERSION.split(".")[0]:
        sys.exit(f"Expected a PostgreSQL 17 test cluster at {data}. Set SPACE_DEV_DIR to a new directory.")


if __name__ == "__main__":
    binaries = runtime(Path(sys.argv[1]))
    prepare_cluster(binaries, Path(sys.argv[2]))
    print(binaries)
