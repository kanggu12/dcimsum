# Install dcimsum on Windows from a GitHub release. Each release carries this script as its
# windows-installer.ps1, with the release written in here and below, and installs that release:
#
#   irm https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-windows-installer.ps1 | iex
#
# It installs the binary only: it starts nothing and registers no service. docs/install.md
# shows how to run it.
#
# Settings, all optional, as environment variables:
#   DCIMSUM_VERSION   release to install (default: the release this script came with; this copy
#                     in the repository installs the latest)
#   DCIMSUM_BIN_DIR   where the binary goes (default: %LOCALAPPDATA%\Programs\dcimsum)
#   DCIMSUM_NO_PATH   set to 1 to leave the user's PATH as it is
#   DCIMSUM_BASE_URL  where releases are downloaded from (mirrors, tests)
#
# Everything runs in a script block of its own: run through iex, the script shares the caller's
# session, and a failure must end the install, not the person's PowerShell window, nor leave
# settings like ErrorActionPreference behind. It runs in Windows PowerShell 5.1, which every
# Windows has, and in PowerShell 7.
& {
  $ErrorActionPreference = 'Stop'
  # Windows PowerShell 5.1 speaks only older TLS unless told otherwise.
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

  # The release this script installs. scripts/installers.sh writes it into the copy each
  # release carries; empty here, so a run from the repository installs the latest.
  $release = ''

  $repo = 'kanggu12/dcimsum'
  $base = if ($env:DCIMSUM_BASE_URL) { $env:DCIMSUM_BASE_URL } else { "https://github.com/$repo/releases/download" }
  if ($env:DCIMSUM_BIN_DIR) {
    $binDir = $env:DCIMSUM_BIN_DIR
  } elseif ($env:LOCALAPPDATA) {
    $binDir = Join-Path $env:LOCALAPPDATA 'Programs\dcimsum'
  } else {
    throw 'dcimsum install: set DCIMSUM_BIN_DIR or LOCALAPPDATA'
  }

  # The machine's own processor, from the machine's environment: a PowerShell that runs as x64
  # on an Arm computer sees AMD64 in its own. The words are those of the release's file names.
  $cpu = [Environment]::GetEnvironmentVariable('PROCESSOR_ARCHITECTURE', 'Device found')
  if (-not $cpu) { $cpu = $env:PROCESSOR_ARCHITECTURE }
  switch ($cpu) {
    'AMD64' { $arch = 'x64' }
    'ARM64' { $arch = 'arm64' }
    default { throw "dcimsum install: no release for $cpu" }
  }

  # The release asked for, else the one this script came with, else the latest: where
  # github.com/<repo>/releases/latest redirects.
  $version = $env:DCIMSUM_VERSION
  if (-not $version) { $version = $release }
  if (-not $version) {
    try {
      $req = [Net.WebRequest]::Create("https://github.com/$repo/releases/latest")
      $req.Method = 'HEAD'
      $resp = $req.GetResponse()
      $url = $resp.ResponseUri.AbsoluteUri
      $resp.Close()
    } catch {
      throw 'dcimsum install: could not find the latest release; on a network that cannot reach GitHub, set DCIMSUM_BASE_URL and DCIMSUM_VERSION'
    }
    # A release redirects to its tag. With none published yet, GitHub lands on the list of
    # releases instead.
    if ($url -notmatch '/releases/tag/(.+)$') { throw 'dcimsum install: no release published yet; set DCIMSUM_VERSION' }
    $version = $Matches[1]
  }
  if (-not $version.StartsWith('v')) { $version = "v$version" }
  # A version goes into a URL and a file name: anything but a version is refused here.
  if ($version -notmatch '^v[A-Za-z0-9.+-]+$') { throw "dcimsum install: not a release: $version" }

  # Every file of a release starts with the name and the version, without its v, and the
  # archive holds a folder of the same name: dcimsum-0.1.0-windows-x64.
  $plain = $version.Substring(1)
  $name = "dcimsum-$plain-windows-$arch"
  $archive = "$name.zip"
  $sums = "dcimsum-$plain-checksums.txt"
  $tmp = Join-Path ([IO.Path]::GetTempPath()) ('dcimsum-' + [Guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Path $tmp | Out-Null
  try {
    Write-Host "downloading $archive"
    $wc = New-Object Net.WebClient
    # Each file on its own, so that the message names the one that failed, and why.
    foreach ($f in @($archive, $sums)) {
      try {
        $wc.DownloadFile("$base/$version/$f", (Join-Path $tmp $f))
      } catch {
        throw "dcimsum install: could not download ${f}: $($_.Exception.InnerException.Message)"
      }
    }
    # Refuse a download whose checksum does not match the release's list. Get-FileHash is
    # missing from some PowerShell setups, so the hash is computed directly.
    $line = Get-Content (Join-Path $tmp $sums) | Where-Object { $_ -match (' ' + [regex]::Escape($archive) + '$') } | Select-Object -First 1
    if (-not $line) { throw "dcimsum install: $archive is not in $sums" }
    $want = ($line -split ' ')[0]
    $sha = [Security.Cryptography.SHA256]::Create()
    $stream = [IO.File]::OpenRead((Join-Path $tmp $archive))
    try { $got = -join ($sha.ComputeHash($stream) | ForEach-Object { $_.ToString('x2') }) } finally { $stream.Close() }
    if ($got -ne $want) { throw "dcimsum install: checksum mismatch for $archive" }

    Expand-Archive -Path (Join-Path $tmp $archive) -DestinationPath (Join-Path $tmp 'x') -Force
    # The binary, out of the archive's folder.
    $new = Join-Path (Join-Path (Join-Path $tmp 'x') $name) 'dcimsum.exe'
    if (-not (Test-Path $new)) { throw "dcimsum install: $archive holds no $name\dcimsum.exe" }
    New-Item -ItemType Directory -Path $binDir -Force | Out-Null
    $exe = Join-Path $binDir 'dcimsum.exe'
    # Copies an earlier install moved aside, once nothing runs them any more.
    Get-ChildItem -Path $binDir -Filter 'dcimsum.exe.*.old' -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
    # Windows writes no file over a program that is running (a server started from it), but it
    # moves one: the running copy goes on under its new name, and the next install removes it.
    if (Test-Path $exe) {
      # A name no earlier copy has, even one a server still runs from.
      $aside = "$exe.$([Guid]::NewGuid().ToString('N')).old"
      Move-Item $exe $aside -Force
      try {
        Copy-Item $new $exe -Force
      } catch {
        # The new copy did not land (a full disk): the old one goes back, as it was.
        Move-Item $aside $exe -Force
        throw
      }
      Remove-Item $aside -Force -ErrorAction SilentlyContinue
    } else {
      Copy-Item $new $exe -Force
    }
    Write-Host "installed $exe"
  } finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
  }

  if ($env:DCIMSUM_NO_PATH -eq '1') {
    # As PowerShell takes it pasted: a path with a space in it, as in many user names, is one
    # quoted word after &, and a quote in it is doubled.
    Write-Host "start it with: & '$($exe.Replace("'", "''"))' serve"
    return
  }
  # The user's PATH gets the folder once, for terminals opened from now on. It is read and
  # written as it is stored, so entries like %USERPROFILE%\bin keep their variables. A PATH
  # stored as a plain string stays one; any other, or a new one, is one Windows expands.
  $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
  try {
    $userPath = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    $kind = [Microsoft.Win32.RegistryValueKind]::ExpandString
    if ($null -ne $key.GetValue('Path') -and $key.GetValueKind('Path') -eq [Microsoft.Win32.RegistryValueKind]::String) {
      $kind = [Microsoft.Win32.RegistryValueKind]::String
    }
    $entries = @($userPath -split ';' | Where-Object { $_ })
    if (-not ($entries | Where-Object { [Environment]::ExpandEnvironmentVariables($_).TrimEnd('\') -eq $binDir.TrimEnd('\') })) {
      $key.SetValue('Path', (@($entries + $binDir) -join ';'), $kind)
      # Tell Windows the environment changed, so that new terminals see it: setting a variable
      # through .NET sends that message.
      [Environment]::SetEnvironmentVariable('DCIMSUM_INSTALLING', '1', 'User')
      [Environment]::SetEnvironmentVariable('DCIMSUM_INSTALLING', $null, 'User')
      Write-Host "added $binDir to your PATH"
    }
  } finally {
    $key.Close()
  }
  # The terminal the installer ran in gets the folder too: iex runs the script in the caller's
  # process, so the command works there right away, not only in terminals opened later.
  $here = @($env:Path -split ';' | Where-Object { $_ -and $_.TrimEnd('\') -eq $binDir.TrimEnd('\') })
  if ($here.Count -eq 0) { $env:Path = (@(@($env:Path -split ';' | Where-Object { $_ }) + $binDir) -join ';') }
  Write-Host 'start it with: dcimsum serve'
}
