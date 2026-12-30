$ErrorActionPreference = "Stop"
Set-Location "$PSScriptRoot/.."
$plugin = "plugins/secret-drop"
New-Item -ItemType Directory -Force "$plugin/bin" | Out-Null
go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$plugin/bin/secret-drop.exe" .
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$path = (Resolve-Path "$plugin/mcp.json").Path
[IO.File]::WriteAllText($path, [IO.File]::ReadAllText($path).Replace('"./bin/secret-drop"', '"./bin/secret-drop.exe"'))
