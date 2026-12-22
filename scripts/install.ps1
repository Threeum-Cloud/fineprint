# Install Fineprint on Windows.
#
#   irm https://raw.githubusercontent.com/threeum-cloud/fineprint/main/scripts/install.ps1 | iex
#
# Downloads the latest release for this CPU, verifies its SHA-256 against the
# release's checksum file, installs fineprint.exe into
# %LOCALAPPDATA%\Programs\fineprint and adds that folder to the user PATH.
# Set $env:FINEPRINT_VERSION to install a specific version.

# The block keeps these settings out of the user's own session.
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue' # the progress bar makes downloads slow
  # Windows PowerShell 5.1 can start with an old TLS version that GitHub refuses.
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  $repo = 'threeum-cloud/fineprint'

  # A 32-bit PowerShell on 64-bit Windows reports the real CPU in ARCHITEW6432.
  $cpu = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
  $arch = switch ($cpu) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { throw "Unsupported CPU: $cpu" }
  }

  $version = $env:FINEPRINT_VERSION
  if (-not $version) {
    $version = (Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest").tag_name
  }
  $version = $version.TrimStart('v')

  $archive = "fineprint_${version}_windows_${arch}.zip"
  $base = "https://github.com/$repo/releases/download/v$version"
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

    # Read the PATH without expanding %VARIABLES% in it, so they stay as they are.
    $key = Get-Item 'HKCU:\Environment'
    $userPath = [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
    if (($userPath -split ';') -notcontains $dest) {
      $newPath = if ($userPath) { $userPath.TrimEnd(';') + ';' + $dest } else { $dest }
      Set-ItemProperty 'HKCU:\Environment' -Name Path -Value $newPath -Type ExpandString
      # Setting any variable this way tells Windows that the PATH changed.
      [Environment]::SetEnvironmentVariable('FINEPRINT_INSTALL', $null, 'User')
      $env:Path = "$env:Path;$dest"
      Write-Host "Added $dest to your PATH"
    }
    Write-Host ''
    Write-Host "Next: run 'fineprint' to check this computer, or 'fineprint demo' to see an example report."
  } finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
  }
}
