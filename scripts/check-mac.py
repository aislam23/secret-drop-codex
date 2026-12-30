"""Exercise native masked controls with the production core and a test-only AppKit build."""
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
    for count in (1, 3, 9, 32):
        names = [f"DEMO_{i}" for i in range(count)]
        actions = ["saved", "Skipped", "Cancelled"] if count == 1 else ["saved", "Cancelled"]
        for index, status in enumerate(actions):
            project = folder / f"demo-{count}-{index}"
            project.mkdir()
            args = {"directory": str(project), "language": "ru"}
            if count == 1:
                args["name"] = names[0]
            else:
                args["names"] = names
            message = {"id": 2, "jsonrpc": "2.0", "method": "tools/call",
                       "params": {"name": "request_secret", "arguments": args}}
            p = subprocess.run([binary, "serve"], input=json.dumps(message)+"\n", text=True,
                               env={**os.environ, "BUTTON": str(index)}, capture_output=True,
                               timeout=10, check=True)
            result = json.loads(p.stdout)["result"]
            assert not result["isError"], (count,status,"dialog failed")
            text = result["content"][0]["text"]
            assert status in text and "sample-" not in p.stdout+p.stderr, (count, status)
            if index == 0:
                expected = "".join(f"{name}='sample-Пример-628-{i}'\n" for i, name in enumerate(names))
                assert (project/".env").read_text() == expected
            else:
                assert not list(project.iterdir())
            print("AppKit",count,status,"OK",flush=True)
