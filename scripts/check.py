"""Check the package with an isolated Codex app server. No sign-in or model needed."""
from contextlib import contextmanager
import json
import os
import pathlib
import shutil
import statistics
import subprocess
import tempfile
import time

root = pathlib.Path.cwd()
codex = os.getenv("TEST_CODEX") or shutil.which("codex")
assert codex
binary = root / "plugins/secret-drop/bin" / ("secret-drop.exe" if os.name == "nt" else "secret-drop")
timings = []
for _ in range(21):
    start = time.perf_counter()
    proc = subprocess.run([binary, "guard"], input=b'{"prompt":"Use Secret Drop"}', capture_output=True, check=True, timeout=5)
    assert not proc.stdout and not proc.stderr
    timings.append(1000*(time.perf_counter()-start))
print("Median guard process time, ms", round(statistics.median(timings), 2), flush=True)
@contextmanager
def test_home():
    # On Windows a Codex catalog refresh can still be closing Git packfiles
    # just after app-server exits. Retry cleanup of this test profile only.
    home = tempfile.TemporaryDirectory(prefix="codex test ")
    try:
        yield home.name
    finally:
        for attempt in range(21):
            try:
                home.cleanup()
                break
            except OSError:
                if attempt == 20:
                    raise
                time.sleep(0.5)

with test_home() as sandbox:
    env = {**os.environ, "CODEX_HOME": sandbox}
    (pathlib.Path(sandbox)/"config.toml").write_text("""
model_provider = "localcheck"
[model_providers.localcheck]
name = "localcheck"
base_url = "http://127.0.0.1:1/v1"
wire_api = "responses"
request_max_retries = 0
stream_max_retries = 0
""")
    for args in [["marketplace", "add", str(root)], ["add", "secret-drop@islamov"]]:
        subprocess.run([codex, "plugin", *args], env=env, check=True, timeout=30)
    p = subprocess.Popen([codex, "app-server", "--listen", "stdio://"], env=env,
                         stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, encoding="utf-8")
    def call(i, method, params):
        req = {"method": method, "params": params}
        if i:
            req["id"] = i
        print(json.dumps(req), file=p.stdin, flush=True)
        if i:
            for line in p.stdout:
                reply = json.loads(line)
                if reply.get("id") == i:
                    return reply["result"]
            raise RuntimeError("Codex stopped")
    try:
        call(1, "initialize", {"clientInfo":{"name":"check","title":"check","version":"0.1.0"},
                               "capabilities":{"experimentalApi":True}})
        call(None, "initialized", {})
        hooks = call(2, "hooks/list", {})["data"][0]["hooks"]
        guard = next(h for h in hooks if h["pluginId"] == "secret-drop@islamov")
        assert guard["eventName"] == "userPromptSubmit" and guard["trustStatus"] == "untrusted"
        print("Registered hook", guard["command"],flush=True)
        if os.name == "nt":
            # Exercise the actual command with Codex's PowerShell invocation and a path with spaces.
            plugin_root = pathlib.Path(guard["sourcePath"]).parent.parent
            for message, blocked in [("Please open Secret Drop", False), ("password=Sample-only!", True)]:
                check = subprocess.run(["pwsh", "-NoProfile", "-Command", guard["command"]],
                    env={**env, "PLUGIN_ROOT":str(plugin_root)},
                    input=json.dumps({"prompt":message}).encode(), capture_output=True, timeout=10)
                assert check.returncode == 0 and not check.stderr, "Windows hook did not start"
                assert (json.loads(check.stdout)["decision"]=="block") if blocked else not check.stdout
            print("PowerShell hook passed", flush=True)
        servers = call(3, "mcpServerStatus/list", {"detail":"toolsAndAuthOnly"})["data"]
        server = next(s for s in servers if "request_secret" in s["tools"])
        manifest = json.loads((root / "plugins/secret-drop/plugin.json").read_text(encoding="utf-8"))
        assert server["serverInfo"]["version"] == manifest["version"]
        schema = server["tools"]["request_secret"]["inputSchema"]
        assert schema["properties"]["names"]["type"] == "array"
        assert "name" in schema["properties"] and "name" not in schema["required"]
        assert any(s["name"] == "secret-drop:secret" for e in call(4,"skills/list",{})["data"] for s in e["skills"])
        print("Codex found the skill, hook and request_secret", flush=True)
    finally:
        p.stdin.close()
        try:
            p.wait(timeout=5)
        except subprocess.TimeoutExpired:
            p.kill()
            p.wait()
    # Only the reviewed test hook in a throwaway profile. A failed
    # guard can reach only the unavailable loopback endpoint.
    with tempfile.TemporaryFile() as log:
        try:
            test = subprocess.run([codex, "exec", "--json", "--skip-git-repo-check", "--ephemeral",
                "--dangerously-bypass-hook-trust", "password=Only-A-Dummy-For-Test"],
                input=b"", env=env, stdout=log, stderr=subprocess.STDOUT, timeout=30)
        finally:
            log.seek(0)
            result = log.read()
            print(result[-2000:].decode("utf-8",errors="replace"),flush=True)
        assert test.returncode==0 and b'"input_tokens":0' in result, "Guard failed in Codex"
    print("Synthetic credential blocked by Codex",flush=True)
