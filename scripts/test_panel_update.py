"""Real local Git remotes + tiny Make fixture test update orchestration, not UI correctness."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class PanelUpdate(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="ykgo-update-test-")
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.seed, self.work, self.remote = [self.root / n for n in ("seed", "work", "remote.git")]
        self.env = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                        GIT_AUTHOR_NAME="Update test", GIT_COMMITTER_NAME="Update test",
                        GIT_AUTHOR_EMAIL="test@example.invalid", GIT_COMMITTER_EMAIL="test@example.invalid",
                        GIT_TERMINAL_PROMPT="0")
        self.run_cmd(self.root, "git", "init", "--bare", "--initial-branch=main", str(self.remote))
        self.seed.mkdir()
        self.run_cmd(self.seed, "git", "init", "-b", "main")
        shutil.copy2(ROOT / "update.sh", self.seed / "update.sh")
        (self.seed / ".gitignore").write_text("/bin/\n/.panel/\n")
        (self.seed / "VERSION").write_text("v1\n")
        (self.seed / "Makefile").write_text(".PHONY: panel-build\npanel-build:\n\tmkdir -p bin\n\tcp VERSION bin/ykgo\n")
        self.run_cmd(self.seed, "git", "add", ".")
        self.run_cmd(self.seed, "git", "commit", "-m", "fixture")
        self.run_cmd(self.seed, "git", "remote", "add", "origin", str(self.remote))
        self.run_cmd(self.seed, "git", "push", "-u", "origin", "main")
        self.run_cmd(self.root, "git", "clone", str(self.remote), str(self.work))

    def run_cmd(self, cwd, *args, check=True):
        return subprocess.run(args, cwd=cwd, env=self.env, check=check, text=True,
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE)

    def update(self, *args):
        return self.run_cmd(self.root, "bash", str(self.work / "update.sh"), *args, check=False)

    def push(self, **changes):
        for name, value in changes.items():
            (self.seed / name).write_text(value)
        self.run_cmd(self.seed, "git", "add", ".")
        self.run_cmd(self.seed, "git", "commit", "-m", "upstream change")
        self.run_cmd(self.seed, "git", "push", "origin", "main")

    def assert_stopped(self, result):
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("UPDATE BUILD SUCCEEDED", result.stdout)
        self.assertFalse((self.work / ".git/ykgo-panel-update.lock").exists())

    def test_real_fast_forward_build_and_ignored_data_preserved(self):
        data = self.work / ".panel"
        data.mkdir(mode=0o700)
        (data / "database.json").write_text("private fixture, never reset\n")
        self.push(VERSION="v2\n")
        result = self.update()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.work / "bin/ykgo").read_text(), "v2\n")
        self.assertEqual((data / "database.json").read_text(), "private fixture, never reset\n")
        self.assertIn("UPDATE BUILD SUCCEEDED", result.stdout)
        self.assertIn("尚未重启", result.stdout)
        self.assertFalse((self.work / ".git/ykgo-panel-update.lock").exists())

    def test_no_remote_change_still_rebuilds(self):
        result = self.update()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.work / "bin/ykgo").read_text(), "v1\n")

    def test_dirty_tracked_refused_without_reset(self):
        (self.work / "VERSION").write_text("operator change\n")
        self.assert_stopped(self.update())
        self.assertEqual((self.work / "VERSION").read_text(), "operator change\n")

    def test_untracked_refused_without_clean(self):
        (self.work / "operator.txt").write_text("keep\n")
        self.assert_stopped(self.update())
        self.assertEqual((self.work / "operator.txt").read_text(), "keep\n")

    def test_non_main_refused(self):
        self.run_cmd(self.work, "git", "switch", "-c", "codex/test")
        self.assert_stopped(self.update())

    def test_detached_head_refused(self):
        self.run_cmd(self.work, "git", "checkout", "--detach")
        self.assert_stopped(self.update())

    def test_ahead_of_remote_refused_without_build_or_reset(self):
        (self.work / "VERSION").write_text("local commit\n")
        self.run_cmd(self.work, "git", "commit", "-am", "operator commit")
        before = self.run_cmd(self.work, "git", "rev-parse", "HEAD").stdout
        self.assert_stopped(self.update())
        self.assertEqual(before, self.run_cmd(self.work, "git", "rev-parse", "HEAD").stdout)
        self.assertFalse((self.work / "bin/ykgo").exists())

    def test_divergence_refused(self):
        (self.work / "VERSION").write_text("local commit\n")
        self.run_cmd(self.work, "git", "commit", "-am", "operator commit")
        self.push(VERSION="upstream commit\n")
        self.assert_stopped(self.update())
        self.assertFalse((self.work / "bin/ykgo").exists())

    def test_build_failure_is_not_success_and_keeps_old_binary(self):
        (self.work / "bin").mkdir()
        binary = self.work / "bin/ykgo"
        binary.write_text("old executable\n")
        self.push(Makefile=".PHONY: panel-build\npanel-build:\n\tfalse\n")
        self.assert_stopped(self.update())
        self.assertEqual(binary.read_text(), "old executable\n")

    def test_build_lock_refuses_pull(self):
        (self.work / "bin/.panel-build-lock").mkdir(parents=True)
        self.push(VERSION="v2\n")
        self.assert_stopped(self.update())
        self.assertEqual((self.work / "VERSION").read_text(), "v1\n")

    def test_update_lock_is_not_removed_by_second_invocation(self):
        lock = self.work / ".git/ykgo-panel-update.lock"
        lock.mkdir()
        result = self.update()
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue(lock.is_dir())
        self.assertFalse((self.work / "bin/ykgo").exists())

    def test_missing_remote_fails_without_build(self):
        self.run_cmd(self.work, "git", "remote", "remove", "origin")
        self.assert_stopped(self.update())
        self.assertFalse((self.work / "bin/ykgo").exists())

    def test_script_can_be_updated_during_pull(self):
        latest = (ROOT / "update.sh").read_text().replace("2/2 Building production", "2/2 Building latest production")
        self.push(**{"update.sh": latest})
        result = self.update()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.work / "update.sh").read_text(), latest)

    def test_unknown_restart_argument_rejected(self):
        self.assert_stopped(self.update("--restart"))
        self.assertFalse((self.work / "bin/ykgo").exists())


class PanelBuildEnvironment(unittest.TestCase):
    def test_explicit_sdk_is_resolved_without_global_path_changes(self):
        compiler = shutil.which("go")
        self.assertIsNotNone(compiler)
        script = (ROOT / "scripts/panel-build.sh").read_text()
        block = script.split("# Resolve SDK", 1)[1].split("# BaoTa manual tasks", 1)[0].split("\n", 1)[1]
        with tempfile.TemporaryDirectory(prefix="ykgo-sdk-env-") as tmp:
            tools = Path(tmp)
            (tools / "dirname").symlink_to(shutil.which("dirname"))
            env = dict(os.environ, PATH=str(tools), YK_GO_BIN=compiler)
            result = subprocess.run([shutil.which("bash"), "-c", "set -euo pipefail\n" + block + "\ncommand -v go"],
                                    env=env, text=True, capture_output=True, check=True)
            self.assertEqual(result.stdout.strip(), compiler)

    def cache_env(self, root, **overrides):
        # Execute the exact environment block, without replacing a real binary.
        script = (ROOT / "scripts/panel-build.sh").read_text()
        block = script.split("# BaoTa manual tasks", 1)[1].split("lock=bin/.panel-build-lock", 1)[0].split("\n", 1)[1]
        env = {k: v for k, v in os.environ.items()
               if k not in ("HOME", "GOPATH", "GOMODCACHE", "GOCACHE", "XDG_CACHE_HOME")}
        env.update(GOTOOLCHAIN="local", **overrides)
        result = subprocess.run(["bash", "-c", "set -euo pipefail\n" + block + "\ngo env GOMODCACHE GOCACHE"],
                                cwd=root, env=env, text=True, capture_output=True, check=True)
        return result.stdout.splitlines()

    def test_no_home_uses_ignored_project_cache(self):
        with tempfile.TemporaryDirectory(prefix="ykgo-cache-env-") as tmp:
            root = Path(tmp).resolve()
            self.assertEqual(self.cache_env(root), [str(root / "bin/.build-cache/gomod"), str(root / "bin/.build-cache/go")])

    def test_explicit_caches_are_preserved(self):
        with tempfile.TemporaryDirectory(prefix="ykgo-cache-env-") as tmp:
            self.assertEqual(self.cache_env(tmp, GOMODCACHE=tmp + "/modules", GOCACHE=tmp + "/compiled"),
                             [tmp + "/modules", tmp + "/compiled"])

    def test_normal_home_keeps_normal_go_paths(self):
        with tempfile.TemporaryDirectory(prefix="ykgo-cache-env-") as tmp:
            paths = self.cache_env(tmp, HOME=str(Path(tmp).resolve()))
            self.assertTrue(all(".build-cache" not in path for path in paths))


if __name__ == "__main__":
    unittest.main()
