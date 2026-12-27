#!/usr/bin/env python3
"""Build and exercise a real NetScope window using only disposable app data."""
import argparse
import os
import platform
import sqlite3
import stat
import subprocess
import sys
import tempfile
import time
from contextlib import closing
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DATABASE = Path("Library/Application Support/NetScope/history.sqlite3")


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def build(folder, arch, bundle):
    subprocess.run(
        ["/usr/bin/xcrun", "clang", "-fobjc-arc", "-framework", "AppKit",
         "-framework", "CoreGraphics", ROOT / "scripts/macos-test-window.m",
         "-o", folder / "test-window"], check=True,
    )
    if bundle is not None:
        exe = bundle.resolve(strict=True) / "Contents/MacOS/NetScope"
        require(exe.is_file() and os.access(exe, os.X_OK), "missing bundle executable")
        return exe
    env = dict(os.environ, GOOS="darwin", GOARCH=arch, CGO_ENABLED="1")
    exe = folder / "netscope"
    subprocess.run(["go", "build", "-mod=readonly", "-o", exe, "."],
                   cwd=ROOT, env=env, check=True)
    return exe


def measure_idle(app):
    # Elapsed processor time measures this child, independent of other jobs on
    # the host. Include at least one idle timer wakeup, excluding window setup.
    def sample():
        require(app.poll() is None, "test process exited during idle period")
        fields = subprocess.check_output(
            ["/bin/ps", "-p", str(app.pid), "-o", "time=", "-o", "rss="],
            text=True, timeout=5,
        ).split()
        cpu = 0.0
        for part in fields[0].split(":"):
            cpu = cpu * 60 + float(part)
        return cpu, int(fields[1]) / 1024

    time.sleep(3)
    start = time.monotonic()
    cpu0, rss0 = sample()
    time.sleep(32)
    cpu1, rss1 = sample()
    elapsed = time.monotonic() - start
    print(f"Idle sample: {elapsed:.2f} s, CPU {cpu1-cpu0:.3f} s "
          f"({100*(cpu1-cpu0)/elapsed:.2f}% of one core), RSS {rss0:.1f} to {rss1:.1f} MiB",
          flush=True)


def run_window(folder, home, exe, profile=False, blocked=False, intel=False):
    tmp = home / "tmp"
    tmp.mkdir(parents=True, exist_ok=True, mode=0o700)
    env = dict(HOME=str(home), CFFIXED_USER_HOME=str(home), TMPDIR=str(tmp) + "/",
               LANG="en_US.UTF-8", PATH="/usr/bin:/bin:/usr/sbin:/sbin")
    # Use files for logs so a noisy failure cannot fill a pipe and block exit.
    with (home / "stderr.log").open("wb") as log:
        command = ["/usr/bin/arch", "-x86_64", exe] if intel else [exe]
        app = subprocess.Popen(command, cwd=home, env=env, stdout=subprocess.DEVNULL, stderr=log)

        def window(action):
            require(app.poll() is None, "test process exited unexpectedly")
            return subprocess.run([folder / "test-window", str(app.pid), exe, action],
                                  env=env, capture_output=True, text=True, timeout=6)

        try:
            deadline = time.monotonic() + 20
            # The opening animation can briefly report a smaller rectangle.
            while time.monotonic() < deadline:
                result = window("bounds")
                if result.returncode == 0:
                    width, height = map(int, result.stdout.split())
                    if width >= 800 and height >= 560:
                        break
                time.sleep(0.2)
            else:
                raise RuntimeError("no visible test window of at least 800x560 in this desktop session")
            if intel:
                require(window("intel").returncode == 0, "unexpected architecture of running universal app")
            if blocked:
                require(not (home / DATABASE).exists(), "opened history without the instance lock")
            else:
                require((home / DATABASE).is_file(), "application did not use the isolated data directory")
                if profile:
                    measure_idle(app)
                duplicate = subprocess.run([exe], cwd=home, env=env, capture_output=True, text=True, timeout=8)
                require("locked or unavailable" in duplicate.stderr, "second instance was not refused")
            require(window("quit").returncode == 0, "AppKit quit request was rejected")
            require(app.wait(timeout=15) == 0, "test application did not exit cleanly")
            scenario = "startup recovery" if blocked else "duplicate refused"
            print(f"PASS {width}x{height}, {scenario}, normal quit", flush=True)
        except Exception:
            message = (home / "stderr.log").read_bytes()[-2000:].decode(errors="replace")
            if message:
                print(message, file=sys.stderr)
            raise
        finally:
            if app.poll() is None:
                app.terminate()
                try:
                    app.wait(timeout=4)
                except subprocess.TimeoutExpired:
                    app.kill()
                    app.wait()


def verify_database(db, expected):
    require(stat.S_IMODE(db.parent.stat().st_mode) == 0o700, "unexpected data directory mode")
    require(stat.S_IMODE(db.stat().st_mode) == 0o600, "unexpected database mode")
    with closing(sqlite3.connect(db.as_uri() + "?mode=ro", uri=True)) as con:
        require(con.execute("PRAGMA integrity_check").fetchall() == [("ok",)], "integrity check failed")
        require(con.execute("PRAGMA user_version").fetchone() == (4,), "unexpected schema")
        require(con.execute("SELECT note FROM records ORDER BY id").fetchall() == expected,
                "unexpected observations after startup")
        for table in ("sessions", "tasks", "target_presets"):
            require(con.execute(f"SELECT count(*) FROM {table}").fetchone() == (0,),
                    f"unexpected entries in {table}")


def exercise(folder, exe, profile):
    home = folder / "first launch"
    db = home / DATABASE
    run_window(folder, home, exe, profile)
    verify_database(db, [])
    # Seed only the new temporary database after the process releases its lock.
    now = time.time_ns() // 1_000_000
    with closing(sqlite3.connect(db.as_uri() + "?mode=rw", uri=True)) as con:
        con.executemany(
            """INSERT INTO records(at_ms,kind,target,route,state,http_status,attempts,success,note,anomaly)
               VALUES(?, 'DNS','fixture.test','Direct','OK',0,1,1,?,'')""",
            [(now - 60 * 86400000, "expired"), (now, "current")],
        )
        con.commit()
    run_window(folder, home, exe)
    verify_database(db, [("current",)])
    print("PASS restart, retention, SQLite integrity, permissions", flush=True)

    with closing(sqlite3.connect(db.as_uri() + "?mode=rw", uri=True)) as con:
        con.execute("PRAGMA user_version = 999")
    newer = db.read_bytes()
    run_window(folder, home, exe)
    require(db.read_bytes() == newer, "application modified a future database schema")
    print("PASS newer schema preserved", flush=True)

    broken = folder / "unreadable database"
    path = broken / DATABASE
    path.parent.mkdir(parents=True)
    fixture = b"invalid database fixture" * 64
    path.write_bytes(fixture)
    run_window(folder, broken, exe)
    require(path.read_bytes() == fixture, "application overwrote an unreadable database")
    print("PASS window available with unreadable database, original bytes preserved", flush=True)

    blocked = folder / "unavailable profile"
    obstruction = (blocked / DATABASE).with_name("instance.sqlite3")
    obstruction.mkdir(parents=True)
    run_window(folder, blocked, exe, blocked=True)
    require(obstruction.is_dir() and not (blocked / DATABASE).exists(),
            "startup recovery modified the unavailable profile")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--measure-idle", action="store_true",
                        help="sample idle process CPU time and resident memory for 32 seconds")
    parser.add_argument("--check-intel-slice", action="store_true",
                        help="launch a universal app's x86_64 slice on a host with Rosetta")
    target = parser.add_mutually_exclusive_group()
    target.add_argument("--app", type=Path, help="test this packaged NetScope.app directly")
    target.add_argument("--arch", choices=("arm64", "amd64"),
                        default="arm64" if platform.machine() == "arm64" else "amd64")
    args = parser.parse_args()
    if sys.platform != "darwin":
        parser.error("a macOS desktop session is required")
    if args.check_intel_slice and args.app is None:
        parser.error("--check-intel-slice requires --app")
    with tempfile.TemporaryDirectory(prefix="netscope-smoke-") as tmp:
        directory = Path(tmp).resolve()
        executable = build(directory, args.arch, args.app)
        exercise(directory, executable, args.measure_idle)
        if args.check_intel_slice:
            home = directory / "intel slice"
            run_window(directory, home, executable, intel=True)
            verify_database(home / DATABASE, [])
            print("PASS universal app x86_64 launch, instance lock, SQLite integrity and quit", flush=True)
