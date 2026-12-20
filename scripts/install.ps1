# Install Local AI Doctor (aidoctor) on Windows.
#
#   irm https://raw.githubusercontent.com/threeum-cloud/local-ai-doctor/main/scripts/install.ps1 | iex
#
# Downloads the latest release for this CPU, verifies its SHA-256 against the
# release's checksum file, installs aidoctor.exe into
# %LOCALAPPDATA%\Programs\aidoctor and adds that folder to the user PATH.
# Set $env:AIDOCTOR_VERSION to install a specific version.

$ErrorActionPreference = 'Stop'
$Repo = 'threeum-cloud/local-ai-doctor'

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
  'AMD64' { 'amd64' }
  'ARM64' { 'arm64' }
  default { throw "Unsupported CPU: $env:PROCESSOR_ARCHITECTURE" }
}

$version = $env:AIDOCTOR_VERSION
if (-not $version) {
  $version = (Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest").tag_name
}
$version = $version.TrimStart('v')

$archive = "aidoctor_${version}_windows_${arch}.zip"
$base = "https://github.com/$Repo/releases/download/v$version"
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("aidoctor-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  Write-Host "Downloading aidoctor $version for windows/$arch"
  Invoke-WebRequest "$base/$archive" -OutFile (Join-Path $tmp $archive) -UseBasicParsing
  Invoke-WebRequest "$base/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt') -UseBasicParsing

  $line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { $_ -match "  $([regex]::Escape($archive))$" }
  if (-not $line) { throw "$archive is not listed in checksums.txt" }
  $expected = ($line -split '\s+')[0]
  $actual = (Get-FileHash (Join-Path $tmp $archive) -Algorithm SHA256).Hash.ToLower()
  if ($expected -ne $actual) { throw "Checksum mismatch for $archive" }
  Write-Host 'Checksum verified'

  $dest = Join-Path $env:LOCALAPPDATA 'Programs\aidoctor'
  New-Item -ItemType Directory -Force -Path $dest | Out-Null
  Expand-Archive (Join-Path $tmp $archive) -DestinationPath $tmp -Force
  Copy-Item (Join-Path $tmp 'aidoctor.exe') (Join-Path $dest 'aidoctor.exe') -Force
  Write-Host "Installed $dest\aidoctor.exe"

  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  if (($userPath -split ';') -notcontains $dest) {
    [Environment]::SetEnvironmentVariable('Path', "$userPath;$dest", 'User')
    Write-Host "Added $dest to your PATH (open a new terminal to use it)"
  }
  Write-Host ''
  Write-Host "Next: run 'aidoctor' to check this computer, or 'aidoctor demo' to see an example report."
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
