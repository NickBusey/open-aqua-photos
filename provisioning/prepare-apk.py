"""Build a signed Aqua Photos APK with cached, pinned build tools."""

import fcntl
import hashlib
import os
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import platform
import secrets
import subprocess
import sys
import tempfile


ANDROID = "https://dl.google.com/android/repository/"
TEMURIN = "https://github.com/adoptium/temurin17-binaries/releases/download/jdk-17.0.21.1%2B2/"
PLATFORM = ("platform-34-ext12_r01.zip", "b8349ff89d0bc40d26c712dcc5eb36ee60f40e203d7589bd4599b9237e98329a")
TOOLS = {
    "Darwin": ("build-tools_r36_macosx.zip", "04e7f3a72044de4926fa038fa0e251a37bba1e1c3fb8beab6f8401bfd9eb4bf3"),
    "Linux": ("build-tools_r36_linux.zip", "5d9ac77fb6ff43d9da518a337b4fcf8f9097113df531d99ccefe80ef7ce8250b"),
}
JDK = {
    ("Darwin", "arm64"): ("aarch64_mac", "2a88ccb044a8fb00957be93245da6357c11b55717511509d147cbcc5d93b2109"),
    ("Darwin", "x86_64"): ("x64_mac", "63a1469b52a8063a9f70e539f815093f3a33ef71e6f901b5f43545dbe4e72858"),
    ("Linux", "x86_64"): ("x64_linux", "0b0ac5eab6db6abaec68c9913bcddb31321e5da411c45073d520d9c125e6f7b4"),
}


def fetch(cache, base_url, filename, checksum):
    destination = cache / filename.removesuffix(".tar.gz").removesuffix(".zip")
    if destination.is_dir():
        return destination

    print(f"Downloading {filename}…", flush=True)
    with tempfile.TemporaryDirectory(dir=cache) as temp:
        archive = Path(temp) / filename
        subprocess.run([
            "curl", "--fail", "--location", "--silent", "--show-error",
            "--proto", "=https", "--proto-redir", "=https", "--retry", "2",
            "--connect-timeout", "15", "--max-time", "1800", "--output", str(archive),
            base_url + filename,
        ], check=True)
        digest = hashlib.sha256()
        with archive.open("rb") as source:
            for chunk in iter(lambda: source.read(1024 * 1024), b""):
                digest.update(chunk)
        if digest.hexdigest() != checksum:
            raise ValueError(f"Download failed checksum verification: {filename}")
        unpacked = Path(temp) / "unpacked"
        unpacked.mkdir()
        if filename.endswith(".zip"):
            subprocess.run(["unzip", "-q", str(archive), "-d", str(unpacked)], check=True)
        else:
            subprocess.run(["tar", "-xf", str(archive), "-C", str(unpacked)], check=True)
        unpacked.rename(destination)
    return destination


def find_one(directory, pattern):
    matches = list(directory.glob(pattern))
    if len(matches) != 1:
        raise ValueError(f"Expected one {pattern} in {directory}")
    return matches[0]


def build(project, cache, signing):
    environment = os.environ.copy()
    system = platform.system()
    host = (system, platform.machine())
    java = Path(environment.get("JAVA_HOME", "")) / "bin" / "javac"
    if bool(environment.get("AQUA_KEYSTORE")) != bool(environment.get("AQUA_KEY_PASS_FILE")):
        raise ValueError("Set both AQUA_KEYSTORE and AQUA_KEY_PASS_FILE to use an existing signing key.")
    need_jdk = not environment.get("JAVA_HOME") or not java.is_file()
    need_tools = not environment.get("ANDROID_BUILD_TOOLS")
    if host not in JDK and (need_jdk or need_tools):
        raise ValueError("Set JAVA_HOME and ANDROID_BUILD_TOOLS for this computer.")
    with ThreadPoolExecutor(max_workers=3) as pool:
        jdk = android = tools = None
        if need_jdk:
            target, checksum = JDK[host]
            package = f"OpenJDK17U-jdk_{target}_hotspot_17.0.21.1_2.tar.gz"
            jdk = pool.submit(fetch, cache, TEMURIN, package, checksum)
        if not environment.get("ANDROID_JAR"):
            android = pool.submit(fetch, cache, ANDROID, *PLATFORM)
        if need_tools:
            tools = pool.submit(fetch, cache, ANDROID, *TOOLS[system])
        if jdk is not None:
            pattern = "*/Contents/Home/bin/javac" if system == "Darwin" else "*/bin/javac"
            environment["JAVA_HOME"] = str(find_one(jdk.result(), pattern).parent.parent)
        if android is not None:
            environment["ANDROID_JAR"] = str(find_one(android.result(), "*/android.jar"))
        if tools is not None:
            environment["ANDROID_BUILD_TOOLS"] = str(find_one(tools.result(), "*/aapt2").parent)

    if not environment.get("AQUA_KEYSTORE"):
        key = signing / "signing.p12"
        password = signing / "password"
        if not key.exists():
            if not password.exists():
                password.write_text(secrets.token_hex(32) + "\n", encoding="ascii")
            with tempfile.TemporaryDirectory(dir=signing) as temp:
                pending = Path(temp) / key.name
                subprocess.run([
                    str(Path(environment["JAVA_HOME"]) / "bin" / "keytool"), "-genkeypair",
                    "-keystore", str(pending), "-storetype", "PKCS12", "-storepass:file", str(password),
                    "-alias", "aqua-photos", "-keyalg", "RSA", "-keysize", "2048",
                    "-validity", "9125", "-dname", "CN=Open Aqua Photos",
                ], check=True)
                pending.rename(key)
        if not password.is_file():
            raise ValueError(f"Restore the signing password file at {password}.")
        environment.update(AQUA_KEYSTORE=str(key), AQUA_KEY_PASS_FILE=str(password))
    subprocess.run(["bash", str(project / "build.sh")], env=environment, check=True)


def main():
    os.umask(0o077)
    project = Path(__file__).resolve().parent.parent
    home = Path.home()
    signing = home / ".local" / "share" / "open-aqua-photos"
    default_cache = home / ("Library/Caches" if platform.system() == "Darwin" else ".cache")
    cache = Path(os.environ.get("XDG_CACHE_HOME") or default_cache) / "open-aqua-photos" / "apk-tools"
    signing.mkdir(mode=0o700, parents=True, exist_ok=True)
    cache.mkdir(mode=0o700, parents=True, exist_ok=True)
    with (signing / "apk-build.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if not (project / "build" / "aqua-photos.apk").is_file():
            build(project, cache, signing)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(f"Could not build the Aqua Photos APK: {error}")
