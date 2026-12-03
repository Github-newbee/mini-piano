# Run from the repository root on Windows x64.
param([switch]$Installer)

$ErrorActionPreference = 'Stop'

$goRoot = go env GOROOT
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$modules = go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/piano
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$notices = @("Go standard library", (Get-Content "$goRoot/LICENSE" -Raw -Encoding UTF8))
foreach ($module in ($modules | Where-Object { $_ } | Sort-Object -Unique)) {
    $name, $version, $directory = $module -split '\|', 3
    $files = Get-ChildItem -LiteralPath $directory -File | Where-Object {
        $_.Name -in 'LICENSE', 'LICENSE.txt', 'LICENSE.md', 'NOTICE', 'THIRD_PARTY_NOTICES.md'
    } | Sort-Object Name
    if (-not $files) { throw "No license files found for $name $version" }
    foreach ($file in $files) {
        $notices += "$name $version - $($file.Name)", (Get-Content -LiteralPath $file.FullName -Raw -Encoding UTF8)
    }
}

New-Item -ItemType Directory -Force -Path build | Out-Null
[IO.File]::WriteAllText((Join-Path $PWD 'build/THIRD_PARTY_NOTICES.txt'), ($notices -join "`n`n"), [Text.UTF8Encoding]::new($false))
$formats = if ($Installer) { 'nsis,zip' } else { 'zip' }
go tool viva package --target windows --arch amd64 --format $formats `
    --file LICENSE=LICENSE `
    --file internal/audio/FluidR3-Pianos.LICENSE.txt=FluidR3-Pianos.LICENSE.txt `
    --file build/THIRD_PARTY_NOTICES.txt=THIRD_PARTY_NOTICES.txt
exit $LASTEXITCODE
