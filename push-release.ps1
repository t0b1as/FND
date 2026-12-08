<#
=============================================================================
  push-release.ps1 - Neue FUNDUS-Revision auf GitHub veroeffentlichen
=============================================================================

  Aufruf (im Ordner mit FND.zip):

      pwsh -File .\push-release.ps1                      # veroeffentlichen
      pwsh -File .\push-release.ps1 -DryRun              # nur bauen + signieren, nichts hochladen
      pwsh -File .\push-release.ps1 -Notes "Meilenstein: Hybrid-Datenzugriff"

  Ablauf:
    1. Prueft Werkzeuge (git, gh, go, fundus-admin), gh-Login und Signaturschluessel.
    2. Liest die Revision aus FND.zip (revision.txt) und prueft sie gegen
       NodeRevision im Go-Code. Die GitHub-Version heisst exakt so (z.B. R427).
    3. Baut fundus-node und fundus-helper fuer linux/arm64 und linux/arm (32 Bit).
    4. Schnuert das Update-Paket FND-<Rev>-update.zip: Binaries + Oberflaeche
       (lua/) + revision.txt + Doku. Genau dieses Paket installieren die Nodes.
    5. Pusht den Quellcode in den Repo-Klon (Commit + Tag <Rev>).
    6. Legt das GitHub-Release <Rev> an (Update-Paket + Quellcode-ZIP).
    7. Signiert das Manifest mit dem Fee-Collector-Schluessel und pusht
       manifest.json. Die Nodes finden die neue Version beim naechsten Abgleich
       (spaetestens nach 15 Minuten) und bieten sie unter
       Einstellungen -> Software-Update zur Installation an.

  Einmalige Voraussetzungen:
    - Git, GitHub CLI (gh auth login), Go 1.24+
    - fundus-admin im PATH (build-admin-tools.ps1 aus "FND admin.zip")
    - Signaturschluessel AUSSERHALB des Repos, Standard: ~\.fundus\feecollector.key
      (Inhalt: FUNDUS_WALLET_PRIV_KEY=0x...). Niemals committen.
=============================================================================
#>
param(
    [string]$ZipPath = ".\FND.zip",
    [string]$Repo    = "t0b1as/FND",
    [string]$RepoDir = "",                                   # lokaler Klon; leer = ..\FND-repo
    [string]$KeyFile = (Join-Path $HOME ".fundus\feecollector.key"),
    [string]$Notes   = "",
    [string]$GoCmd   = "go",
    [switch]$DryRun,
    [switch]$RebuildAdmin    # fundus-admin auch dann neu bauen, wenn es aktuell ist
)

# "Continue": Windows PowerShell 5.1 wertet umgeleitete stderr-Ausgaben externer
# Programme (git, gh) sonst als Abbruch. Exit-Codes werden ueberall geprueft,
# wichtige Cmdlets brechen per -ErrorAction Stop selbst ab.
$ErrorActionPreference = "Continue"
function Step([string]$t) { Write-Host "`n==> $t" -ForegroundColor Cyan }
function Ok([string]$t)   { Write-Host "    OK   $t" -ForegroundColor Green }
function Info([string]$t) { Write-Host "         $t" -ForegroundColor Gray }
function Fail([string]$t) { Write-Host "    FEHLER  $t" -ForegroundColor Red; exit 1 }
function Run([string]$what, [scriptblock]$cmd) {
    & $cmd
    if ($LASTEXITCODE -ne 0) { Fail "$what (Exit $LASTEXITCODE)" }
}

Add-Type -AssemblyName System.IO.Compression.FileSystem

# Logik-Version DIESES Skripts. Wird nur erhoeht, wenn sich am Ablauf etwas
# aendert, das fuer ein Release noetig ist. Neuere Skripte im ZIP ersetzen
# dieses automatisch (siehe "Skripte aktualisieren").
$ScriptVersion = 5
Write-Host "push-release.ps1 - Skript-Version $ScriptVersion" -ForegroundColor Cyan

# -- 1. Voraussetzungen -------------------------------------------------------
Step "Voraussetzungen pruefen"
# Werkzeuge suchen: erst PATH, dann uebliche Installationsorte. Frisch
# installierte Programme fehlen sonst oft im PATH der offenen PowerShell.
function Find-Tool([string]$name, [string[]]$candidates, [string]$hint, [switch]$Optional) {
    $c = Get-Command $name -ErrorAction SilentlyContinue
    if ($c) { return $c.Source }
    foreach ($p in $candidates) {
        if ($p -and (Test-Path $p)) { return (Resolve-Path $p).Path }
    }
    if ($Optional) { return $null }
    Fail "$name nicht gefunden. $hint"
}
$pf   = $env:ProgramFiles
$pf86 = ${env:ProgramFiles(x86)}
$lad  = $env:LOCALAPPDATA
$here = $PSScriptRoot
$GIT = Find-Tool "git" @("$pf\Git\cmd\git.exe", "$pf86\Git\cmd\git.exe", "$lad\Programs\Git\cmd\git.exe") `
    "Installieren: winget install --id Git.Git"
$GH  = Find-Tool "gh" @("$pf\GitHub CLI\gh.exe", "$pf86\GitHub CLI\gh.exe", "$lad\Programs\GitHub CLI\gh.exe") `
    "Das ist die GitHub CLI (nicht GitHub Desktop). Installieren: winget install --id GitHub.cli - danach neues PowerShell-Fenster oeffnen und einmal 'gh auth login'."
$GO  = Find-Tool $GoCmd @("$pf\Go\bin\go.exe", "$env:USERPROFILE\go\bin\go.exe", "$env:USERPROFILE\sdk\go\bin\go.exe") `
    "Installieren: winget install --id GoLang.Go"
# fundus-admin (Signierwerkzeug) hat eine EIGENE Versionsnummer (ADMIN_VERSION
# im Admin-Paket), unabhaengig von der Revision. FND.zip nennt in ADMIN_REQUIRED
# die mindestens noetige. Das gebaute Werkzeug merkt sich seine Version in
# bin\fundus-admin.version. "FND admin.zip" wird also nur gebraucht, wenn sich am
# Signieren etwas geaendert hat – sonst genuegt das vorhandene Werkzeug.
New-Item -ItemType Directory -Force -Path (Join-Path $here "bin") -ErrorAction Stop | Out-Null
$FA = Join-Path $here "bin\fundus-admin.exe"
$adminVerFile = Join-Path $here "bin\fundus-admin.version"
function Get-HaveAdminVer {
    if ((Test-Path $FA) -and (Test-Path $adminVerFile)) {
        $v = ((Get-Content $adminVerFile -TotalCount 1) -replace '\D', '')
        if ($v) { return [int]$v }
    }
    return 0
}
function Get-ZipEntryText([string]$zip, [string]$name) {
    try {
        $z = [IO.Compression.ZipFile]::OpenRead($zip)
        try {
            $e = $z.Entries | Where-Object { $_.FullName -eq $name } | Select-Object -First 1
            if (-not $e) { return "" }
            $r = New-Object IO.StreamReader($e.Open())
            try { return $r.ReadToEnd() } finally { $r.Dispose() }
        } finally { $z.Dispose() }
    } catch { return "" }
}
$haveAdmin = Get-HaveAdminVer
$adminZip = Join-Path $here "FND admin.zip"
if (Test-Path $adminZip) {
    $zipAdmin = [int](("0" + ((Get-ZipEntryText $adminZip "ADMIN_VERSION") -replace '\D', '')))
    if ($RebuildAdmin -or $zipAdmin -gt $haveAdmin -or $haveAdmin -eq 0) {
        Info "Baue fundus-admin A$zipAdmin aus 'FND admin.zip' (ca. 1 Min.)..."
        $adm = Join-Path ([IO.Path]::GetTempPath()) ("fnd-admin-" + [guid]::NewGuid().ToString("N").Substring(0, 8))
        Expand-Archive -Path $adminZip -DestinationPath $adm -Force -ErrorAction Stop
        Remove-Item Env:GOOS, Env:GOARCH, Env:GOARM -ErrorAction SilentlyContinue   # fuer Windows bauen
        Push-Location (Join-Path $adm "go")
        try {
            Run "go mod tidy (admin)" { & $GO mod tidy }
            Run "Build fundus-admin" { & $GO build -ldflags "-s -w" -o $FA ./cmd/fundus-admin }
        } finally {
            Pop-Location
            Remove-Item -Recurse -Force $adm -ErrorAction SilentlyContinue
        }
        Set-Content -Path $adminVerFile -Value $zipAdmin -Encoding ASCII
        $haveAdmin = $zipAdmin
        Ok "fundus-admin A$zipAdmin gebaut: $FA"
    } else {
        Ok "fundus-admin A$haveAdmin ist aktuell ('FND admin.zip' A$zipAdmin) - kein Neubau"
    }
} elseif ($haveAdmin -gt 0) {
    Ok "fundus-admin A$haveAdmin vorhanden"
} else {
    Fail "fundus-admin fehlt oder hat keine Versionsangabe. Einmalig 'FND admin.zip' neben das Skript legen - danach nur noch, wenn ein Release es verlangt."
}
Info "git: $GIT"
Info "gh:  $GH"
Info "go:  $GO"
Info "fundus-admin: $FA"
& $GH auth status *> $null
if ($LASTEXITCODE -ne 0) { Fail "GitHub CLI nicht angemeldet - einmal 'gh auth login' ausfuehren" }
if (-not (Test-Path $ZipPath)) { Fail "ZIP nicht gefunden: $ZipPath" }
if (-not (Test-Path $KeyFile)) { Fail "Signaturschluessel fehlt: $KeyFile" }
$keyFull = (Resolve-Path $KeyFile -ErrorAction Stop).Path
Ok "git, gh, go, fundus-admin, Schluessel vorhanden"

# -- Quellcode-Fingerabdruck -----------------------------------------------------
# SHA-256 ueber alle .go-Dateien in cmd/fundus-node, cmd/fundus-helper, internal
# (Pfade relativ zu go/, mit "/", ordinal sortiert; je Datei: Pfad, 0x00, Inhalt,
# 0x00). Erste 16 Hex-Zeichen. Identisch zur Berechnung beim Packen (SOURCE_FP).
# Erkennt gemischte/veraltete Quellordner, bevor gebaut wird.
function Get-FundusSourceFP([string]$GoDir) {
    $root = (Resolve-Path $GoDir).Path.TrimEnd('\', '/')
    $list = New-Object System.Collections.Generic.List[string]
    foreach ($d in @('cmd\fundus-node', 'cmd\fundus-helper', 'internal')) {
        $p = Join-Path $root $d
        if (Test-Path $p) {
            Get-ChildItem -Path $p -Recurse -File -Force | Where-Object { $_.Extension -eq '.go' } | ForEach-Object {
                $list.Add($_.FullName.Substring($root.Length + 1).Replace('\', '/'))
            }
        }
    }
    $arr = $list.ToArray()
    [Array]::Sort($arr, [StringComparer]::Ordinal)
    $ms = New-Object System.IO.MemoryStream
    $zero = [byte[]]@(0)
    foreach ($rel in $arr) {
        $nb = [System.Text.Encoding]::UTF8.GetBytes($rel)
        $ms.Write($nb, 0, $nb.Length); $ms.Write($zero, 0, 1)
        $cb = [System.IO.File]::ReadAllBytes((Join-Path $root ($rel.Replace('/', '\'))))
        $ms.Write($cb, 0, $cb.Length); $ms.Write($zero, 0, 1)
    }
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $h = $sha.ComputeHash($ms.ToArray())
    return ((($h | ForEach-Object { $_.ToString('x2') }) -join '').Substring(0, 16))
}

# -- 2. Revision lesen --------------------------------------------------------
Step "Revision ermitteln"
$work = Join-Path ([IO.Path]::GetTempPath()) ("fnd-release-" + [guid]::NewGuid().ToString("N").Substring(0, 8))
$src  = Join-Path $work "src"
$bund = Join-Path $work "bundle"
New-Item -ItemType Directory -Force -Path $src, (Join-Path $bund "bin") -ErrorAction Stop | Out-Null
Expand-Archive -Path $ZipPath -DestinationPath $src -Force -ErrorAction Stop

$revNum = ((Get-Content (Join-Path $src "revision.txt") -TotalCount 1) -replace '\D', '')
if (-not $revNum) { Fail "revision.txt im ZIP fehlt oder ist leer" }
$VER = "R$revNum"
$goRev = (Select-String -Path (Join-Path $src "go\internal\api\server.go") -Pattern 'NodeRevision = "(R\d+)"').Matches[0].Groups[1].Value
if ($goRev -ne $VER) { Fail "revision.txt ($VER) passt nicht zu NodeRevision im Code ($goRev)" }
$fp = Get-FundusSourceFP (Join-Path $src "go")
$fpFile = Join-Path $src "go\SOURCE_FP"
if (Test-Path $fpFile) {
    $want = (Get-Content $fpFile -TotalCount 1).Trim()
    if ($want -and $want -ne $fp) {
        Write-Host "  [WARNUNG] Quellcode-Fingerabdruck $fp statt $want (SOURCE_FP im ZIP) - bitte melden." -ForegroundColor Yellow
    } else { Ok "Quellcode-Fingerabdruck $fp stimmt" }
} else { Info "Kein SOURCE_FP im ZIP - Fingerabdruck $fp (ungeprueft)" }
Ok "Version $VER"
# Signierwerkzeug: reicht die vorhandene Version fuer dieses Release?
$reqAdminFile = Join-Path $src "ADMIN_REQUIRED"
$reqAdmin = 0
if (Test-Path $reqAdminFile) { $reqAdmin = [int](("0" + ((Get-Content $reqAdminFile -TotalCount 1) -replace '\D', ''))) }
if ($haveAdmin -lt $reqAdmin) {
    $others = (Get-ChildItem -Path $here -Filter "FND admin*.zip" -ErrorAction SilentlyContinue | ForEach-Object { $_.Name }) -join ", "
    Fail ("Dieses Release braucht fundus-admin A$reqAdmin (vorhanden: A$haveAdmin). Bitte die neue 'FND admin.zip' neben das Skript legen. " +
          "Hinweis: Der Browser speichert neue Downloads oft als 'FND admin (1).zip'. Gefunden: $others")
}
Ok "fundus-admin A$haveAdmin genuegt (noetig: A$reqAdmin)"

# Skripte aktualisieren: Liegen im ZIP geaenderte Fassungen der Skripte, die
# auch hier liegen, werden sie ersetzt – nur bei echter Aenderung. Ist das
# Release-Skript selbst in einer NEUEREN Logik-Version dabei, wird nach dem
# Ersetzen abgebrochen: bitte einfach erneut starten.
$updated = @()
$restart = $false
foreach ($sn in @("push-release.ps1", "deploy-fundus.ps1", "deploy-all-pis.ps1", "deploy-fundus-arch.ps1", "build-binary.ps1")) {
    $new = Join-Path $src $sn
    $old = Join-Path $here $sn
    if ((Test-Path $new) -and (Test-Path $old) -and ((Get-FileHash $new).Hash -ne (Get-FileHash $old).Hash)) {
        if ($sn -eq "push-release.ps1") {
            $m = Select-String -Path $new -Pattern '\$ScriptVersion = (\d+)'
            if ($m -and [int]$m.Matches[0].Groups[1].Value -gt $ScriptVersion) { $restart = $true }
        }
        Copy-Item $new $old -Force -ErrorAction Stop
        $updated += $sn
    }
}
if ($updated.Count -gt 0) { Ok ("Skripte aktualisiert: " + ($updated -join ", ")) }
if ($restart) {
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
    Fail "push-release.ps1 wurde auf eine neuere Version aktualisiert - bitte einfach erneut starten."
}

if (-not $DryRun) {
    & $GH release view $VER -R $Repo *> $null
    if ($LASTEXITCODE -eq 0) { Fail "Release $VER existiert auf GitHub bereits - Revision erhoehen" }
}

# R958: Oeffentlicher ML-DSA-65-Schluessel der Releases. Er wird beim Bauen im
# Programm verankert - Nodes mit diesem Stand nehmen danach nur noch Updates an,
# die zusaetzlich zu secp256k1 auch mit ML-DSA unterschrieben sind. Der geheime
# Seed liegt in der Schluesseldatei (beim ersten Mal erzeugt fundus-admin ihn
# und haengt ihn dort an - die Datei danach neu sichern).
$pqPub = ((& $FA pq-pub --key-file $keyFull) -join "").Trim()
if ($LASTEXITCODE -ne 0 -or $pqPub -notmatch '^[0-9a-f]{3904}$') {
    Fail "fundus-admin pq-pub lieferte keinen ML-DSA-Schluessel (Schluesseldatei beschreibbar? fundus-admin A2 oder neuer?)"
}
# R964: Der Schluessel steht fest im Quelltext (release_pq.pub). Passt die
# Schluesseldatei nicht dazu, wuerde kein Node dieses Release annehmen.
$pqFest = Join-Path $src "go\internal\update\release_pq.pub"
if (Test-Path $pqFest) {
    $fest = ((Get-Content $pqFest -Raw) + "").Trim().ToLower()
    if ($fest -and $fest -ne $pqPub.ToLower()) {
        Fail "Der ML-DSA-Schluessel der Schluesseldatei passt nicht zum fest eingetragenen Release-Schluessel (release_pq.pub). Falsche Schluesseldatei?"
    }
}
$pqFlag = "-X github.com/fundus/node/internal/update.ReleasePQPublic=$pqPub"
Ok ("ML-DSA-Schluessel der Releases: " + $pqPub.Substring(0, 16) + "... (wird im Programm verankert)")

# -- 3. Binaries bauen --------------------------------------------------------
Step "Binaries bauen (linux/arm64 + linux/arm)"
# Go-Toolchain wie deploy-fundus.ps1 (R938): mind. 1.26.11 bzw. 1.27.4
# (Sicherheitsrelease 10.11.2026). Aeltere Versionen laden den Stand selbst.
$env:GOTOOLCHAIN = ""
$gv = (& $GO env GOVERSION 2>$null)
$gvNum = [version]"0.0.0"
if ($gv -match '^go(\d+)\.(\d+)(?:\.(\d+))?') { $gvNum = [version]("{0}.{1}.{2}" -f $Matches[1], $Matches[2], $(if ($Matches[3]) { $Matches[3] } else { 0 })) }
if (($gvNum -ge [version]"1.27.4") -or ($gvNum.Major -eq 1 -and $gvNum.Minor -eq 26 -and $gvNum.Build -ge 11)) {
    Info "Go: $gv"
} else {
    $env:GOTOOLCHAIN = "go1.26.11"
    Info "Go $gv ist zu alt - baue mit go1.26.11 (wird beim ersten Mal automatisch geladen)"
}
Push-Location (Join-Path $src "go")
try {
    # Wie deploy-fundus.ps1: go.mod/go.sum mit dem Code abgleichen. Der
    # abgeglichene Stand wird mit dem Quellcode ins Repo uebernommen.
    Run "go mod tidy" { & $GO mod tidy }
    Run "go mod download" { & $GO mod download }
    foreach ($arch in @("arm64", "arm")) {
        $env:GOOS = "linux"; $env:GOARCH = $arch; $env:CGO_ENABLED = "0"
        if ($arch -eq "arm") { $env:GOARM = "7" } else { Remove-Item Env:GOARM -ErrorAction SilentlyContinue }
        Run "Build fundus-node ($arch)" {
            & $GO build -trimpath -ldflags "-s -w -X main.Version=$VER -X github.com/fundus/node/internal/api.SourceFingerprint=$fp $pqFlag" -o (Join-Path $bund "bin\fundus-node-linux-$arch") ./cmd/fundus-node
        }
        Run "Build fundus-helper ($arch)" {
            & $GO build -trimpath -ldflags "-s -w -X main.Version=$VER $pqFlag" -o (Join-Path $bund "bin\fundus-helper-linux-$arch") ./cmd/fundus-helper
        }
        Ok "linux/$arch"
    }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:GOARM, Env:CGO_ENABLED, Env:GOTOOLCHAIN -ErrorAction SilentlyContinue
    Pop-Location
}

# -- 4. Update-Paket ----------------------------------------------------------
Step "Update-Paket schnueren"
Copy-Item -Recurse -Force (Join-Path $src "lua") (Join-Path $bund "lua") -ErrorAction Stop
# R860: Werkzeuge mit ins signierte Paket - der Update-Helfer spielt sie ein
# und richtet damit z.B. den Funkempfang (setup-aeronautik.sh) ohne SSH ein.
$tools = Join-Path $src "tools"
if (Test-Path $tools) { Copy-Item -Recurse -Force $tools (Join-Path $bund "tools") -ErrorAction Stop }
foreach ($f in @("revision.txt", "MANUAL.md", "README.md")) {
    $p = Join-Path $src $f
    if (Test-Path $p) { Copy-Item -Force $p $bund }
}
$bundleZip = Join-Path $work "FND-$VER-update.zip"
# ZIP selbst schreiben: Windows PowerShell 5.1 (CreateFromDirectory) legt die
# Pfade mit Backslashes ab ("bin\fundus-node"). unzip auf dem Pi meldet das als
# Fehler (Exit 1) - Nodes bis R446 brechen die Installation dann ab.
Add-Type -AssemblyName System.IO.Compression
$baseLen = ((Resolve-Path $bund).Path.TrimEnd('\')).Length + 1
$fs = [IO.File]::Open($bundleZip, [IO.FileMode]::Create)
try {
    $za = New-Object IO.Compression.ZipArchive($fs, [IO.Compression.ZipArchiveMode]::Create)
    try {
        Get-ChildItem -Path $bund -Recurse -File | ForEach-Object {
            $rel = $_.FullName.Substring($baseLen).Replace('\', '/')
            [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($za, $_.FullName, $rel, [IO.Compression.CompressionLevel]::Optimal)
        }
    } finally { $za.Dispose() }
} finally { $fs.Dispose() }
# Gegenpruefung: kein Eintrag mit Backslash, Binaries fuer beide Architekturen vorhanden.
$zr = [IO.Compression.ZipFile]::OpenRead($bundleZip)
try {
    $names = @($zr.Entries | ForEach-Object { $_.FullName })
} finally { $zr.Dispose() }
if ($names | Where-Object { $_ -like '*\*' }) { Fail "Update-Paket enthaelt Backslash-Pfade" }
foreach ($need in @("bin/fundus-node-linux-arm64", "bin/fundus-helper-linux-arm64", "bin/fundus-node-linux-arm", "lua/app.lua", "revision.txt")) {
    if ($names -notcontains $need) { Fail "Update-Paket unvollstaendig: $need fehlt" }
}
Ok ("FND-$VER-update.zip ({0:N1} MB)" -f ((Get-Item $bundleZip).Length / 1MB))

$assetName = "FND-$VER-update.zip"
$assetUrl  = "https://github.com/$Repo/releases/download/$VER/$assetName"

# -- Manifest signieren (auch im DryRun, zur Kontrolle) -----------------------
Step "Manifest signieren"
$desc = if ($Notes) { "FUNDUS $VER - $Notes" } else { "FUNDUS $VER" }
$manifestJson = (& $FA sign --version $VER --desc $desc --zip $bundleZip --url $assetUrl --key-file $keyFull) -join "`n"
if ($LASTEXITCODE -ne 0) { Fail "Signieren fehlgeschlagen" }
try { $mf = $manifestJson | ConvertFrom-Json } catch { Fail "fundus-admin lieferte kein gueltiges JSON" }
if ($mf.version -ne $VER -or -not $mf.signature) { Fail "Manifest unvollstaendig (Version/Signatur)" }
if (-not $mf.pq_signature) { Fail "Manifest ohne ML-DSA-Unterschrift (fundus-admin zu alt?)" }
Ok "signiert, Hash $($mf.node_argon2.Substring(0,16))..."

if ($DryRun) {
    Step "DryRun - nichts hochgeladen"
    Info "Update-Paket: $bundleZip"
    Info "Manifest:"
    Write-Host $manifestJson
    exit 0
}

# -- 5. Quellcode pushen ------------------------------------------------------
Step "Quellcode in den Repo-Klon uebernehmen"
if (-not $RepoDir) { $RepoDir = Join-Path (Split-Path $PSScriptRoot -Parent) "FND-repo" }
if (-not (Test-Path (Join-Path $RepoDir ".git"))) {
    Info "Klone $Repo nach $RepoDir"
    Run "git clone" { & $GIT clone "https://github.com/$Repo.git" $RepoDir }
}
Run "git pull" { & $GIT -C $RepoDir pull --ff-only }

# Spiegeln: .git, manifest.json, .gitignore und LICENSE bleiben; Binaries und
# Schluessel kommen nie ins Repo.
robocopy $src $RepoDir /MIR /NFL /NDL /NJH /NJS /NP `
    /XD .git bin node_modules artifacts cache target `
    /XF manifest.json .gitignore LICENSE *.key .env | Out-Null
if ($LASTEXITCODE -ge 8) { Fail "robocopy (Exit $LASTEXITCODE)" }

$gi = Join-Path $RepoDir ".gitignore"
$giText = if (Test-Path $gi) { Get-Content $gi -Raw } else { "" }
foreach ($line in @("*.key", "feecollector*", "bin/", ".env")) {
    if ($giText -notmatch [regex]::Escape($line)) { Add-Content -Path $gi -Value $line }
}

Run "git add" { & $GIT -C $RepoDir add -A }
& $GIT -C $RepoDir diff --cached --quiet
if ($LASTEXITCODE -ne 0) {
    $commitMsg = "FUNDUS $VER"
    if ($Notes) { $commitMsg = "FUNDUS $VER - $Notes" }
    Run "git commit" { & $GIT -C $RepoDir commit -q -m $commitMsg }
}
Run "git tag"  { & $GIT -C $RepoDir tag -a $VER -m "FUNDUS $VER" }
Run "git push" { & $GIT -C $RepoDir push -q origin HEAD }
Run "git push tag" { & $GIT -C $RepoDir push -q origin $VER }
Ok "Quellcode und Tag $VER gepusht"

# -- 6. GitHub-Release --------------------------------------------------------
Step "GitHub-Release $VER anlegen"
$notesText = if ($Notes) { $Notes } else { "FUNDUS $VER" }
$notesText += "`n`nInstallation auf laufenden Nodes: Einstellungen -> Software-Update -> Jetzt installieren.`nNeuinstallation: siehe MANUAL.md."
# Quellpaket unter seinem ECHTEN Namen hochladen: "datei#name" setzt bei gh nur
# die Anzeige-Beschriftung – der Download hieß sonst weiter "FND.zip" (404 im
# Installer, der FND-<Rev>-source.zip lädt).
$sourceZip = Join-Path $work "FND-$VER-source.zip"
Copy-Item -Path (Resolve-Path $ZipPath).Path -Destination $sourceZip -Force -ErrorAction Stop
Run "gh release create" {
    & $GH release create $VER "$bundleZip#$assetName" "$sourceZip" `
        -R $Repo -t "FUNDUS $VER" -n $notesText --verify-tag
}
Ok "https://github.com/$Repo/releases/tag/$VER"

# -- 7. Manifest veroeffentlichen ----------------------------------------------
Step "Manifest veroeffentlichen"
[IO.File]::WriteAllText((Join-Path $RepoDir "manifest.json"), $manifestJson + "`n", (New-Object Text.UTF8Encoding($false)))
Run "git add manifest" { & $GIT -C $RepoDir add manifest.json }
Run "git commit manifest" { & $GIT -C $RepoDir commit -q -m "Update-Manifest $VER" }
Run "git push manifest" { & $GIT -C $RepoDir push -q origin HEAD }
Ok "manifest.json gepusht"

Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
Write-Host "`nFertig: FUNDUS $VER ist veroeffentlicht." -ForegroundColor Green
Write-Host "Die Nodes bieten das Update spaetestens in 15 Minuten unter Einstellungen -> Software-Update an." -ForegroundColor Green
