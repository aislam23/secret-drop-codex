"""Run the production MCP core with a separate auto-clicking AppKit test build."""
from pathlib import Path
import tempfile
import subprocess
import os
import shutil
import json

with tempfile.TemporaryDirectory() as tmp:
    folder = Path(tmp)
    binary = folder / "secret-drop"
    shutil.copy2("plugins/secret-drop/bin/secret-drop", binary)
    subprocess.run(["swiftc", "-D", "UI_TEST", "native/window.swift", "-o", folder / "secret-window"], check=True)
    for index, status in enumerate(["saved", "Skipped", "Cancelled"]):
        project = folder / str(index)
        project.mkdir()
        args = {"name": "DEMO_LOGIN", "directory": str(project), "language": "ru"}
        message = {"id": 2, "jsonrpc": "2.0", "method": "tools/call",
                   "params": {"name": "request_secret", "arguments": args}}
        p = subprocess.run([binary, "serve"], input=json.dumps(message)+"\n", text=True,
                           env={**os.environ, "BUTTON": str(index)}, capture_output=True,
                           timeout=10, check=True)
        text = json.loads(p.stdout)["result"]["content"][0]["text"]
        assert status in text and "sample-" not in p.stdout+p.stderr
        if index == 0:
            assert (project/".env").read_text() == "DEMO_LOGIN='sample-Пример-628'\n"
        else:
            assert not list(project.iterdir())
        print("AppKit",status,"OK")
