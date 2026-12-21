# Install Fineprint (fineprint) on Windows.
#
#   irm https://raw.githubusercontent.com/threeum-cloud/fineprint/main/scripts/install.ps1 | iex
#
# Downloads the latest release for this CPU, verifies its SHA-256 against the
# release's checksum file, installs fineprint.exe into
# %LOCALAPPDATA%\Programs\fineprint and adds that folder to the user PATH.
# Set $env:FINEPRINT_VERSION to install a specific version.

$ErrorActionPreference = 'Stop'
$Repo = 'threeum-cloud/fineprint'

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
  'AMD64' { 'amd64' }
  'ARM64' { 'arm64' }
  default { throw "Unsupported CPU: $env:PROCESSOR_ARCHITECTURE" }
}

$version = $env:FINEPRINT_VERSION
if (-not $version) {
  $version = (Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest").tag_name
}
$version = $version.TrimStart('v')

$archive = "fineprint_${version}_windows_${arch}.zip"
$base = "https://github.com/$Repo/releases/download/v$version"
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("fineprint-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  Write-Host "Downloading fineprint $version for windows/$arch"
  Invoke-WebRequest "$base/$archive" -OutFile (Join-Path $tmp $archive) -UseBasicParsing
  Invoke-WebRequest "$base/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt') -UseBasicParsing

  $line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { $_ -match "  $([regex]::Escape($archive))$" }
  if (-not $line) { throw "$archive is not listed in checksums.txt" }
  $expected = ($line -split '\s+')[0]
  $actual = (Get-FileHash (Join-Path $tmp $archive) -Algorithm SHA256).Hash.ToLower()
  if ($expected -ne $actual) { throw "Checksum mismatch for $archive" }
  Write-Host 'Checksum verified'

  $dest = Join-Path $env:LOCALAPPDATA 'Programs\fineprint'
  New-Item -ItemType Directory -Force -Path $dest | Out-Null
  Expand-Archive (Join-Path $tmp $archive) -DestinationPath $tmp -Force
  Copy-Item (Join-Path $tmp 'fineprint.exe') (Join-Path $dest 'fineprint.exe') -Force
  Write-Host "Installed $dest\fineprint.exe"

  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  if (($userPath -split ';') -notcontains $dest) {
    [Environment]::SetEnvironmentVariable('Path', "$userPath;$dest", 'User')
    Write-Host "Added $dest to your PATH (open a new terminal to use it)"
  }
  Write-Host ''
  Write-Host "Next: run 'fineprint' to check this computer, or 'fineprint demo' to see an example report."
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
