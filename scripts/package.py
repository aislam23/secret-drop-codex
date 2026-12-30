"""Build all three local marketplaces on macOS from a clean source checkout."""
from pathlib import Path
import os
import subprocess
import hashlib
import shutil
import zipfile
import json

root = Path(__file__).resolve().parents[1]
os.chdir(root)
plugin = Path("plugins/secret-drop")
ver = json.loads((plugin / "plugin.json").read_text())["version"]
dist = Path("dist") / ver
dist.mkdir(parents=True,exist_ok=True)
subprocess.run(["scripts/build-mac.sh"], check=True)
hashes=[]
for platform,arch in [("macos",None),("windows","amd64"),("windows-arm64","arm64")]:
    folder = dist/platform
    folder.mkdir()
    for name in [".agents/plugins/marketplace.json","README.md","LICENSE",
                 plugin/"plugin.json", plugin/"mcp.json", plugin/"hooks/hooks.json",
                 plugin/"skills/secret/SKILL.md"]:
        dest=folder/name
        dest.parent.mkdir(parents=True,exist_ok=True)
        shutil.copy2(name,dest)
    bin_dir = folder/plugin/"bin"
    bin_dir.mkdir()
    if arch:
        config=folder/plugin/"mcp.json"
        config.write_text(config.read_text().replace('"./bin/secret-drop"', '"./bin/secret-drop.exe"'))
        subprocess.run(["go","build","-trimpath","-buildvcs=false","-ldflags=-s -w",
                        "-o",bin_dir/"secret-drop.exe","."],check=True,
                       env={**os.environ,"GOOS":"windows","GOARCH":arch,"CGO_ENABLED":"0"})
    else:
        for binary in ["secret-drop","secret-window"]:
            shutil.copy2(plugin/"bin"/binary,bin_dir/binary)
    package=dist/f"secret-drop-{ver}-{platform}.zip"
    with zipfile.ZipFile(package,"w",compression=zipfile.ZIP_DEFLATED,compresslevel=9) as out:
        for path in sorted(folder.rglob("*")):
            if path.is_file():
                out.write(path,path.relative_to(folder))
    hashes.append(hashlib.sha256(package.read_bytes()).hexdigest()+"  "+package.name)
    print(package,package.stat().st_size)
(dist/"SHA256SUMS").write_text("\n".join(hashes)+"\n")
