# Install a release build with the Windows installer it carries, as people would, from a folder
# laid out as a release is: the archives and the checksums under the release's name. The
# installer runs through Invoke-Expression, as `irm ... | iex` runs it. It installs into this
# machine's folders and changes the user's PATH, so it runs only in a throwaway container or on
# a CI runner:
#
#   make snapshot
#   pwsh test/installers.ps1 dist build/installers
#
# On Windows it also runs the binary, replaces it while a server runs from it, and checks the
# user's PATH. Elsewhere (PowerShell on Linux) it checks the rest, and the choice of archive for
# each processor, which a Windows machine reads from its own settings.
param([string]$Dist = 'dist', [string]$Installers = 'build/installers')
$ErrorActionPreference = 'Stop'
if ($env:DCIMSUM_THROWAWAY -ne '1' -and $env:GITHUB_ACTIONS -ne 'true') {
  throw 'installers.ps1 installs into this machine''s folders: run it in a throwaway container'
}
# $IsWindows is not there in Windows PowerShell 5.1, which runs on Windows only.
$onWindows = ($PSVersionTable.PSEdition -ne 'Core') -or $IsWindows

function Fail([string]$why) { throw "FAIL: $why" }

$script = (Resolve-Path (Join-Path $Installers 'windows-installer.ps1')).Path
# 1. It parses, in the PowerShell that runs this.
$errors = $null
[void][System.Management.Automation.Language.Parser]::ParseFile($script, [ref]$null, [ref]$errors)
if ($errors.Count -gt 0) { Fail "the installer does not parse: $($errors[0].Message)" }
$text = [IO.File]::ReadAllText($script)
if ($text -notmatch "(?m)^  \`$release = '(v[^']+)'") { Fail 'the installer names no release' }
$v = $Matches[1]
$plain = $v.Substring(1)
Write-Host "ok   parses, installs $v"

$work = Join-Path ([IO.Path]::GetTempPath()) ('dcimsum-test-' + [Guid]::NewGuid().ToString('N'))
$rel = Join-Path (Join-Path $work 'rel') $v
New-Item -ItemType Directory -Path $rel | Out-Null
Copy-Item (Join-Path $Dist "dcimsum-$plain-windows-*.zip") $rel
Copy-Item (Join-Path $Dist "dcimsum-$plain-checksums.txt") $rel
# The address of a folder: file:///C:/... on Windows, file:///tmp/... elsewhere. [Uri] takes a
# path that starts with / for a relative address.
function FileUrl([string]$p) {
  $p = $p -replace '\\', '/'
  if ($p.StartsWith('/')) { return "file://$p" }
  return "file:///$p"
}
$base = FileUrl (Join-Path $work 'rel')

# The binary each archive holds, to compare the installed one with.
function Inside([string]$arch) {
  $x = Join-Path $work "x-$arch"
  Expand-Archive -Path (Join-Path $rel "dcimsum-$plain-windows-$arch.zip") -DestinationPath $x -Force
  return (Get-FileHash -Algorithm SHA256 (Join-Path $x "dcimsum-$plain-windows-$arch\dcimsum.exe")).Hash
}

# Install runs the installer with the settings given, as iex runs it, and gives back the message
# it failed with, or nothing.
function Install([hashtable]$settings) {
  $names = @('DCIMSUM_BASE_URL', 'DCIMSUM_BIN_DIR', 'DCIMSUM_VERSION', 'DCIMSUM_NO_PATH', 'PROCESSOR_ARCHITECTURE')
  $saved = @{}
  foreach ($n in $names) { $saved[$n] = [Environment]::GetEnvironmentVariable($n) }
  try {
    foreach ($k in $settings.Keys) { [Environment]::SetEnvironmentVariable($k, $settings[$k]) }
    Invoke-Expression $text | Out-Host
    return ''
  } catch {
    return $_.Exception.Message
  } finally {
    foreach ($n in $names) { [Environment]::SetEnvironmentVariable($n, $saved[$n]) }
  }
}

$bin = Join-Path $work 'bin'
$exe = Join-Path $bin 'dcimsum.exe'
$x64 = Inside 'x64'
# On Windows, the PATH is checked further down; elsewhere there is no PATH in a registry.
$path = if ($onWindows) { '' } else { '1' }
# The Windows runs are on x64: there the installer reads the processor from the machine.
$cpu = 'AMD64'
if ($onWindows -and [Environment]::GetEnvironmentVariable('PROCESSOR_ARCHITECTURE', 'Machine') -ne 'AMD64') {
  throw 'installers.ps1 runs on an x64 Windows'
}
$userPath = if ($onWindows) { [Environment]::GetEnvironmentVariable('Path', 'User') } else { $null }
$processPath = $env:Path
$server = $null
try {
  # 2. It installs the release it came with.
  $err = Install @{ DCIMSUM_BASE_URL = $base; DCIMSUM_BIN_DIR = $bin; DCIMSUM_NO_PATH = $path; PROCESSOR_ARCHITECTURE = $cpu }
  if ($err) { Fail "the install: $err" }
  if ((Get-FileHash -Algorithm SHA256 $exe).Hash -ne $x64) { Fail 'the installed binary is not the release''s' }
  if ($onWindows) {
    $said = (& $exe version | Out-String).Trim()
    if ($said -ne "dcimsum $v") { Fail "the binary says $said" }
  }
  Write-Host 'ok   installs the binary of the release'

  # 3. It replaces the binary, also while a server runs from it on Windows, and leaves nothing
  # beside it.
  if ($onWindows) {
    $data = Join-Path $work 'data'
    $server = Start-Process -FilePath $exe -ArgumentList @('serve', '--data', $data, '--listen', '127.0.0.1:0') -PassThru -WindowStyle Hidden
    Start-Sleep -Seconds 2
    if ($server.HasExited) { Fail 'the server did not start' }
  }
  $err = Install @{ DCIMSUM_BASE_URL = $base; DCIMSUM_BIN_DIR = $bin; DCIMSUM_NO_PATH = $path; PROCESSOR_ARCHITECTURE = $cpu }
  if ($err) { Fail "the install over a running server: $err" }
  if ($server) {
    if ($server.HasExited) { Fail 'the install stopped the running server' }
    Stop-Process -Id $server.Id -Force
    $server.WaitForExit()
    $server = $null
  }
  # The copy moved aside for the running server goes at the next install.
  $null = Install @{ DCIMSUM_BASE_URL = $base; DCIMSUM_BIN_DIR = $bin; DCIMSUM_NO_PATH = $path; PROCESSOR_ARCHITECTURE = $cpu }
  $left = @(Get-ChildItem -Path $bin | ForEach-Object { $_.Name })
  if ($left.Count -ne 1 -or $left[0] -ne 'dcimsum.exe') { Fail "the installs left: $($left -join ', ')" }
  Write-Host 'ok   replaces the binary'

  # 4. A download that does not match the checksums is refused, and the binary there stays.
  $bad = Join-Path $work 'bad'
  Copy-Item -Recurse (Join-Path $work 'rel') $bad
  $zip = Join-Path (Join-Path $bad $v) "dcimsum-$plain-windows-x64.zip"
  [IO.File]::AppendAllText($zip, 'x')
  $before = (Get-FileHash -Algorithm SHA256 $exe).Hash
  $err = Install @{ DCIMSUM_BASE_URL = (FileUrl $bad); DCIMSUM_BIN_DIR = $bin; DCIMSUM_NO_PATH = '1'; PROCESSOR_ARCHITECTURE = 'AMD64' }
  if ($err -notmatch [regex]::Escape("checksum mismatch for dcimsum-$plain-windows-x64.zip")) { Fail "a wrong checksum: $err" }
  if ((Get-FileHash -Algorithm SHA256 $exe).Hash -ne $before) { Fail 'the refused install changed the binary' }
  Write-Host 'ok   refuses a wrong checksum'

  # 5. A release that is not there fails, with its name.
  $err = Install @{ DCIMSUM_BASE_URL = $base; DCIMSUM_BIN_DIR = $bin; DCIMSUM_NO_PATH = '1'; DCIMSUM_VERSION = '0.0.1'; PROCESSOR_ARCHITECTURE = $cpu }
  if ($err -notmatch 'could not download dcimsum-0\.0\.1-windows-') { Fail "a release that is not there: $err" }
  Write-Host 'ok   names a release that is not there'

  # 6. The start command it prints, for a folder with a space and a quote in it, is that path
  # as PowerShell reads it pasted.
  $odd = Join-Path $work "my bin's"
  $saved = $env:DCIMSUM_BASE_URL, $env:DCIMSUM_BIN_DIR, $env:DCIMSUM_NO_PATH, $env:PROCESSOR_ARCHITECTURE
  try {
    $env:DCIMSUM_BASE_URL, $env:DCIMSUM_BIN_DIR, $env:DCIMSUM_NO_PATH, $env:PROCESSOR_ARCHITECTURE = $base, $odd, '1', $cpu
    $said = Invoke-Expression $text 6>&1 | Out-String
  } finally {
    $env:DCIMSUM_BASE_URL, $env:DCIMSUM_BIN_DIR, $env:DCIMSUM_NO_PATH, $env:PROCESSOR_ARCHITECTURE = $saved
  }
  if ($said -notmatch '(?m)^start it with: (.+) serve\s*$') { Fail "no start command: $said" }
  $cmd = $Matches[1]
  $errors = $null
  $ast = [System.Management.Automation.Language.Parser]::ParseInput($cmd, [ref]$null, [ref]$errors)
  $call = $ast.EndBlock.Statements[0].PipelineElements[0]
  if ($errors.Count -gt 0 -or $call.InvocationOperator -ne 'Ampersand' -or $call.CommandElements[0].Value -ne (Join-Path $odd 'dcimsum.exe')) {
    Fail "the printed command is not the path: $cmd"
  }
  Write-Host 'ok   prints a start command that pastes as it is'

  if (-not $onWindows) {
    # 7. Each processor gets its archive; Windows reads it from the machine's settings, so this
    # runs where there are none.
    $arm = Join-Path $work 'arm'
    $err = Install @{ DCIMSUM_BASE_URL = $base; DCIMSUM_BIN_DIR = $arm; DCIMSUM_NO_PATH = '1'; PROCESSOR_ARCHITECTURE = 'ARM64' }
    if ($err) { Fail "the arm64 install: $err" }
    if ((Get-FileHash -Algorithm SHA256 (Join-Path $arm 'dcimsum.exe')).Hash -ne (Inside 'arm64')) { Fail 'ARM64 did not get the arm64 binary' }
    $err = Install @{ DCIMSUM_BASE_URL = $base; DCIMSUM_BIN_DIR = $arm; DCIMSUM_NO_PATH = '1'; PROCESSOR_ARCHITECTURE = 'x86' }
    if ($err -notmatch 'no release for x86') { Fail "x86: $err" }
    Write-Host 'ok   picks the archive of each processor'
  }

  if ($onWindows) {
    # 8. The user's PATH has the folder once, after two installs.
    $entries = @([Environment]::GetEnvironmentVariable('Path', 'User') -split ';' | Where-Object { $_.TrimEnd('\') -eq $bin.TrimEnd('\') })
    if ($entries.Count -ne 1) { Fail "the user's PATH has the folder $($entries.Count) times" }
    Write-Host 'ok   adds the folder to the user''s PATH once'
    # 9. The terminal the installer ran in finds the command by name, once.
    $here = @($env:Path -split ';' | Where-Object { $_.TrimEnd('\') -eq $bin.TrimEnd('\') })
    if ($here.Count -ne 1) { Fail "this terminal's PATH has the folder $($here.Count) times" }
    if (-not (Get-Command dcimsum -ErrorAction SilentlyContinue)) { Fail 'dcimsum is not found by name in this terminal' }
    Write-Host 'ok   the command works in the terminal it was installed from'
  }
} finally {
  if ($server -and -not $server.HasExited) { Stop-Process -Id $server.Id -Force }
  if ($onWindows) { [Environment]::SetEnvironmentVariable('Path', $userPath, 'User') }
  $env:Path = $processPath
  Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}
Write-Host "installers: all passed for $v"
