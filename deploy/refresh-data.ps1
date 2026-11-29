# 경로 데이터 갱신(이슈 #189): OSM·지하철 시간표·버스 노선을 새로 받아 GTFS·OTP 그래프를 다시 만들고, 개발 OTP 에서
# 검사를 통과하면 운영 OTP·api 를 새 데이터로 다시 띄운다. 검사에 실패하면 받기 전 파일로 되돌리고, 새 데이터로 띄워 둔
# 개발·운영 OTP·api 는 이전 데이터로 다시 띄운다.
#   .\deploy\refresh-data.ps1              # 한 번 실행(운영 교체까지)
#   .\deploy\refresh-data.ps1 -SkipProd    # 개발 OTP 검사까지만(운영 OTP·api 는 그대로, 디스크의 데이터는 새것으로 남아 운영
#                                          # 컨테이너가 다시 뜨면 — 재부팅 등 — 새 데이터를 읽는다)
#   .\deploy\refresh-data.ps1 -Recover     # 끝나지 못한 이전 실행(PC 꺼짐·시간 초과·Ctrl+C)의 백업으로 되돌리기만 한다
#   .\deploy\refresh-data.ps1 -BusOnly     # 버스 노선 목록·정류장·경로만 하루 한도 안에서 다시 받는다(gtfs/cache 만 바뀐다,
#                                          # 기록 otp/refresh/bus-only.log)
#   .\deploy\refresh-data.ps1 -Register    # 작업 스케줄러 등록: 갱신(매달 1일 14:00, 그때 PC 가 꺼져 있었으면 로그온 뒤),
#                                          # 버스 노선 받기(매달 28일 14:00 -BusOnly, 같은 규칙), 복구(로그온 5분 뒤 -Recover)
# 기록: otp/refresh/<시각>/ — refresh.log, 받기 전 파일(backup/), 정확도 대조(eval-*), 출구 번호 대조(entrance-check.md).
# 실행이 끝날 때(성공·실패) 최근 $KeepRuns 개 폴더만 남긴다. 성공한 실행의 수치는 otp/refresh/last-success.json 에 남아
# 다음 실행의 급감 검사 기준이 된다. 종료 코드: 0 성공, 2 성공했지만 경고 있음(refresh.log 의 '경고:' 줄), 1 실패.
param(
    [switch]$Register,
    [switch]$SkipProd,
    [switch]$Recover,
    [switch]$BusOnly,
    [int]$KeepRuns = 2,
    # 버스 정류장·경로 조회를 실행마다 기능별로 이만큼까지 부른다. 서울시 노선정보조회의 상세기능별 일일 트래픽 1,000건
    # (2026-11-29 공공데이터포털 확인)에서 손으로 확인할 몫을 남긴 값이다. 28일(-BusOnly)과 1일 두 번이면 노선 1,354개
    # (2026-11-29)를 다 받는다. 포털 한도나 노선 수가 바뀌면 다시 정한다.
    [ValidateRange(1, 2147483647)][int]$BusBudget = 950
)
$ErrorActionPreference = 'Continue' # 네이티브 명령은 단계마다 $LASTEXITCODE 로 본다
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
# Go·Python 출력(UTF-8)의 한글 수치 줄을 읽어 검사하므로 콘솔 인코딩을 맞춘다. PowerShell 5.1 기본은 cp949 다.
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$env:PYTHONIOENCODING = 'utf-8'
# 개발 OTP 가 운영과 같은 그래프를 읽게 한다(.env.dev 의 OTP_DIR 이 다른 체크아웃을 가리켜도). 셸 값이 --env-file 보다 우선한다.
$env:OTP_DIR = '../otp'

if ($Register) {
    $ErrorActionPreference = 'Stop' # 이 블록에는 네이티브 명령이 없다
    $names = 'seoul-route 데이터 갱신', 'seoul-route 데이터 갱신 복구', 'seoul-route 버스 노선 받기'
    # New-ScheduledTaskTrigger 에는 '매달' 이 없고, CIM 월간 트리거(MSFT_TaskMonthlyTrigger)는 Set-ScheduledTask 가
    # "매개 변수가 틀립니다" 로 거부한다(2026-11-29 실측). 한 번 등록한 작업 XML 의 트리거를 매달 $day 일 14:00 으로 바꿔
    # 다시 등록한다.
    function Register-Monthly([string]$name, [string]$taskArgs, [int]$day) {
        $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $taskArgs -WorkingDirectory $root
        $once = New-ScheduledTaskTrigger -Once -At '14:00'
        Register-ScheduledTask -TaskName $name -Action $action -Trigger $once -Settings $settings -Force | Out-Null
        $first = Get-Date -Day $day -Hour 14 -Minute 0 -Second 0
        if ($first -le (Get-Date)) { $first = $first.AddMonths(1) }
        $months = ('January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October',
            'November', 'December' | ForEach-Object { "<$_ />" }) -join ''
        $calendar = "<Triggers><CalendarTrigger><StartBoundary>$($first.ToString('s'))</StartBoundary>" +
            "<Enabled>true</Enabled><ScheduleByMonth><DaysOfMonth><Day>$day</Day></DaysOfMonth>" +
            "<Months>$months</Months></ScheduleByMonth></CalendarTrigger></Triggers>"
        $xml = [regex]::Replace((Export-ScheduledTask -TaskName $name), '(?s)<Triggers>.*?</Triggers>', $calendar)
        Register-ScheduledTask -TaskName $name -Xml $xml -Force | Out-Null
        $xml = Export-ScheduledTask -TaskName $name
        if ($xml -notmatch '<ScheduleByMonth>' -or $xml -notmatch "<Day>$day</Day>" -or $xml -notmatch '<December />') {
            throw "매달 ${day}일 트리거가 저장되지 않았다: $xml"
        }
    }
    try {
        $arg = "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$PSCommandPath`""
        $settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -ExecutionTimeLimit (New-TimeSpan -Hours 3) `
            -DontStopIfGoingOnBatteries -AllowStartIfOnBatteries
        Register-Monthly $names[0] $arg 1
        Register-Monthly $names[2] "$arg -BusOnly" 28 # 1일 갱신과 이틀에 나눠 버스 노선을 다 받는다(위 BusBudget)
        $recoverAction = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument "$arg -Recover" `
            -WorkingDirectory $root
        $logon = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
        $logon.Delay = 'PT5M' # Docker Desktop 이 뜰 시간
        Register-ScheduledTask -TaskName $names[1] -Action $recoverAction -Trigger $logon -Settings $settings `
            -Force | Out-Null
    } catch {
        foreach ($n in $names) { Unregister-ScheduledTask -TaskName $n -Confirm:$false -ErrorAction SilentlyContinue }
        Write-Host "등록 실패(셋 다 지움): $($_.Exception.Message)"
        exit 1
    }
    Write-Host ("등록: '$($names[0])'(매달 1일 14:00, 놓치면 로그온 뒤), '$($names[2])'(매달 28일 14:00 -BusOnly, " +
        "같은 규칙), '$($names[1])'(로그온 5분 뒤 -Recover)")
    exit 0
}

# 한 번에 하나만 돈다. lock 은 PID·그 프로세스 시작 시각·실행 폴더 세 줄이다(재부팅 뒤 PID 재사용을 시작 시각으로 가린다).
# 주인이 죽은 lock 의 실행 폴더는 끝나지 못한 실행이라 아래에서 그 백업으로 되돌린다.
$refreshRoot = Join-Path $root 'otp\refresh'
New-Item -ItemType Directory -Force -Path $refreshRoot | Out-Null
$lock = Join-Path $refreshRoot '.lock'
$staleRun = $null
if (Test-Path $lock) {
    $owner = @(Get-Content $lock -Encoding UTF8 -ErrorAction SilentlyContinue)
    $proc = $null
    if ($owner.Count -ge 1 -and $owner[0] -match '^\d+$') {
        $proc = Get-Process -Id ([int]$owner[0]) -ErrorAction SilentlyContinue
    }
    if ($proc -and ($owner.Count -lt 2 -or $proc.StartTime.ToString('o') -eq $owner[1])) {
        Write-Host "중단: 다른 갱신이 돌고 있다(PID $($owner[0]))"
        if ($BusOnly) { # 작업 창이 숨겨져 있어 위 출력은 사라진다
            "$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss') 버스 노선만 받기 건너뜀 — 다른 갱신이 돌고 있다(PID $($owner[0]))" |
                Out-File -FilePath (Join-Path $refreshRoot 'bus-only.log') -Encoding utf8
        }
        exit 1
    }
    if ($owner.Count -ge 3) { $staleRun = $owner[2] }
}

# 버스 노선만 받기: gtfs/cache 만 고치고 데이터 파일·컨테이너는 건드리지 않는다. 받기는 성공한 응답으로만 파일을 덮어써서
# 백업이 필요 없고, lock 을 쓰지 않아 끝나지 못한 갱신의 복구 정보를 덮지 않는다(다른 갱신이 돌고 있으면 위에서 건너뛰고
# bus-only.log 에 그 줄을 남긴다). 종료 코드: 0 성공, 2 일부 노선 실패, 1 실패·건너뜀.
if ($BusOnly) {
    Push-Location gtfs
    $global:LASTEXITCODE = -1
    $out = & go run ./cmd/gtfsgen fetch -budget $BusBudget 2>&1
    $code = $LASTEXITCODE
    Pop-Location
    @("$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss') 버스 노선만 받기(-budget $BusBudget), 종료 코드 $code") + @($out) |
        Out-File -FilePath (Join-Path $refreshRoot 'bus-only.log') -Encoding utf8
    if ($code -ne 0) { exit 1 }
    if (@($out | Select-String -Pattern '\(\d+\)( 경로)?: ').Count -gt 0) { exit 2 }
    exit 0
}

$staleOpen = $staleRun -and (Test-Path (Join-Path $staleRun 'backup.ok')) -and
    -not (Test-Path (Join-Path $staleRun 'done'))
if ($Recover -and -not $staleOpen) {
    if ($staleRun) { Remove-Item $lock -ErrorAction SilentlyContinue }
    exit 0
}

$runDir = Join-Path $refreshRoot "$(Get-Date -Format 'yyyyMMdd-HHmmss')"
$backupDir = Join-Path $runDir 'backup'
New-Item -ItemType Directory -Force -Path $backupDir | Out-Null
$log = Join-Path $runDir 'refresh.log'
Set-Content -Path $lock -Value @($PID, (Get-Process -Id $PID).StartTime.ToString('o'), $runDir) -Encoding UTF8
$script:warnings = 0
function Write-Log([string]$msg) {
    $line = "$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss') $msg"
    try { Add-Content -Path $log -Value $line -Encoding UTF8 -ErrorAction Stop } catch {} # 다른 프로그램이 열어 둬도 갱신은 이어 간다
    Write-Host $line
}
function Write-Warn([string]$msg) {
    $script:warnings++
    Write-Log "경고: $msg"
}

$java = if ($env:JAVA25) { $env:JAVA25 } else { "$env:USERPROFILE\tools\jdk-25.0.4.1+1\bin\java.exe" }
$data = Join-Path $root 'otp\data'
# 받거나 다시 만드는 파일. 실패하면 이것들을 되돌린다(원본 남한 OSM 은 받기가 성공했을 때만 바꾼다).
$tracked = @('seoul.osm.pbf', 'subway-entrances.csv', 'subway-stations.csv', 'crossings.csv', 'rail-ways.csv',
    'seoul-metro-timetable.csv', 'kric-stations.csv', 'kric-timetable.csv', 'seoul-gtfs.zip')

function Restore-Backup([string]$from) {
    $failed = @()
    $pairs = @()
    foreach ($f in $tracked) { $pairs += , @($f, (Join-Path $data $f)) }
    $pairs += , @('graph.obj', (Join-Path $root 'otp\graph.obj'))
    $pairs += , @('gtfs-out.zip', (Join-Path $root 'gtfs\out\seoul-gtfs.zip'))
    foreach ($p in $pairs) {
        $b = Join-Path $from $p[0]
        if (-not (Test-Path $b)) { continue } # 받기 전에도 없던 파일
        try { Copy-Item $b $p[1] -Force -ErrorAction Stop } catch { $failed += $p[0] }
    }
    if ($failed.Count -gt 0) { Write-Log "되돌리지 못한 파일: $($failed -join ', ') — $from 에서 손으로 복사한다" }
}

# docker compose 를 부르고 종료 코드를 돌려준다(compose 진행 출력은 stderr 로 나와 버린다).
function Invoke-Compose([string]$envFile, [string]$file, [string[]]$composeArgs) {
    docker compose --env-file $envFile -f $file @composeArgs 2>&1 | Out-Null
    return $LASTEXITCODE
}

# 개발(띄워져 있을 때만)·운영 OTP 를 디스크의 그래프로 다시 만들고 api 를 재시작한다. 되돌린 뒤에 부른다.
# 다시 띄우지 못한 스택이 있으면 $false.
function Restart-Stacks([bool]$dev, [bool]$prod) {
    $ok = $true
    if ($dev -and (docker ps -q -f name=seoul-route-dev-otp-1)) {
        $a = Invoke-Compose '.env.dev' 'deploy/compose.dev.yml' @('up', '-d', '--force-recreate', 'otp')
        $b = Invoke-Compose '.env.dev' 'deploy/compose.dev.yml' @('restart', 'api')
        if ($a -ne 0 -or $b -ne 0) { Write-Log '개발 OTP·api 를 다시 띄우지 못했다 — docker compose 로 손으로 띄운다'; $ok = $false }
        else { Write-Log '개발 OTP·api 를 이전 데이터로 다시 띄움' }
    }
    if ($prod) {
        $a = Invoke-Compose '.env' 'deploy/compose.yml' @('up', '-d', '--force-recreate', 'otp')
        $b = Invoke-Compose '.env' 'deploy/compose.yml' @('restart', 'api')
        if ($a -ne 0 -or $b -ne 0) { Write-Log '운영 OTP·api 를 다시 띄우지 못했다 — docker compose 로 손으로 띄운다'; $ok = $false }
        else { Write-Log '운영 OTP·api 를 이전 데이터로 다시 띄움' }
    }
    return $ok
}

# 최근 $KeepRuns 개 실행 폴더만 남긴다. 끝나지 못한 실행은 시작할 때 되돌린 뒤라 지워도 된다.
function Remove-OldRuns {
    Get-ChildItem $refreshRoot -Directory | Sort-Object Name -Descending | Select-Object -Skip $KeepRuns |
        ForEach-Object { Remove-Item $_.FullName -Recurse -Force -ErrorAction SilentlyContinue }
}

function Stop-Run([string]$why, [bool]$restore = $true, [bool]$devTouched = $false, [bool]$prodTouched = $false) {
    Write-Log "실패: $why"
    if ($restore) {
        Restore-Backup $backupDir
        Write-Log '받기 전 파일로 되돌림'
        $null = Restart-Stacks $devTouched $prodTouched
    }
    Set-Content (Join-Path $runDir 'done') 'failed'
    Remove-OldRuns
    Remove-Item $lock -ErrorAction SilentlyContinue
    exit 1
}

function Invoke-Step([string]$name, [scriptblock]$block) {
    Write-Log "== $name"
    $global:LASTEXITCODE = -1 # 명령을 못 찾으면 $LASTEXITCODE 가 바뀌지 않아 직전 값이 남는다
    $out = & $block 2>&1
    $code = $LASTEXITCODE
    $out | Out-File -FilePath (Join-Path $runDir "$($name -replace '[^\w가-힣-]', '_').log") -Encoding utf8
    return $code
}

function Wait-Health([string]$url, [int]$seconds) {
    for ($i = 0; $i -lt $seconds / 5; $i++) {
        Start-Sleep -Seconds 5
        try {
            $h = Invoke-RestMethod -Uri "$url/health" -TimeoutSec 5
            if ($h.otp -eq 'ok' -and $h.db -eq 'ok') { return $true }
        } catch {}
    }
    return $false
}

$prev = $null
$lastFile = Join-Path $root 'otp\refresh\last-success.json'
if (Test-Path $lastFile) { $prev = Get-Content $lastFile -Raw -Encoding UTF8 | ConvertFrom-Json }

function Get-LineCount([string]$path) {
    if (-not (Test-Path $path)) { return 0 }
    $n = 0
    foreach ($chunk in Get-Content $path -ReadCount 10000) { $n += $chunk.Count }
    return $n
}

Write-Log $(if ($Recover) { "복구 시작 → $runDir" } else { "갱신 시작 → $runDir" })
# 0. 끝나지 못한 이전 실행(PC 꺼짐·시간 초과·Ctrl+C)은 그 실행의 백업으로 되돌린다. 그 실행이 새 데이터로 띄웠거나 재부팅으로
#    컨테이너가 새 데이터를 읽었을 수 있어 OTP·api 도 다시 띄운다(Docker 가 꺼져 있으면 뜰 때 되돌린 파일을 읽는다).
if ($staleOpen) {
    Write-Log "이전 실행이 끝나지 못했다($staleRun) — 그 실행의 백업으로 되돌린다"
    Restore-Backup (Join-Path $staleRun 'backup')
    Set-Content (Join-Path $staleRun 'done') 'recovered'
}
docker info 2>&1 | Out-Null
if ($LASTEXITCODE -ne 0) { Stop-Run 'Docker 가 꺼져 있다' $false }
$restarted = if ($staleOpen) { Restart-Stacks $true $true } else { $true }
if ($Recover) {
    Write-Log $(if ($restarted) { '복구 완료' } else { '복구: 파일은 되돌렸지만 OTP·api 를 다시 띄우지 못했다' })
    Set-Content (Join-Path $runDir 'done') 'recover'
    Remove-OldRuns
    Remove-Item $lock -ErrorAction SilentlyContinue
    exit $(if ($restarted) { 0 } else { 1 })
}

# 1. 백업. 끝나면 backup.ok 를 남긴다 — 이 실행이 끝나지 못했을 때 다음 실행이 온전한 백업인지 보고 되돌린다.
try {
    foreach ($f in $tracked) {
        if (Test-Path (Join-Path $data $f)) { Copy-Item (Join-Path $data $f) $backupDir -ErrorAction Stop }
    }
    Copy-Item (Join-Path $root 'otp\graph.obj') (Join-Path $backupDir 'graph.obj') -ErrorAction Stop
    if (Test-Path 'gtfs\out\seoul-gtfs.zip') {
        Copy-Item 'gtfs\out\seoul-gtfs.zip' (Join-Path $backupDir 'gtfs-out.zip') -ErrorAction Stop
    }
} catch { Stop-Run "백업: $($_.Exception.Message)" $false }
Set-Content (Join-Path $runDir 'backup.ok') 'ok'
Write-Log '백업 완료'

# 2. OSM 받기(남한 전체 약 290MB). 다 받은 뒤에만 원본을 바꾼다.
$pbf = Join-Path $data 'south-korea-latest.osm.pbf'
$part = "$pbf.part"
$ProgressPreference = 'SilentlyContinue'
try {
    Invoke-WebRequest -Uri 'https://download.geofabrik.de/asia/south-korea-latest.osm.pbf' -OutFile $part -UseBasicParsing -TimeoutSec 1800
} catch { Remove-Item $part -ErrorAction SilentlyContinue; Stop-Run "OSM 받기: $($_.Exception.Message)" }
if ((Get-Item $part).Length -lt 200MB) { Remove-Item $part; Stop-Run 'OSM 파일이 200MB 보다 작다' }
Move-Item $part $pbf -Force
Write-Log "OSM 받음 ($([math]::Round((Get-Item $pbf).Length / 1MB)) MB)"

# 3. 추출·오버라이드(하나라도 실패하면 되돌린다). 오버라이드 목록에서 대상 way·노드가 새 OSM 에 없는 항목은 빼고
#    적용하고(--skip-missing) 경고로 남긴다 — 목록을 고칠지는 사람이 본다.
if ((Invoke-Step 'extract_seoul.py' { python 'otp\extract_seoul.py' }) -ne 0) { Stop-Run "extract_seoul.py (로그 $runDir)" }
if ((Invoke-Step 'patch_osm.py' { python 'otp\patch_osm.py' --skip-missing }) -ne 0) { Stop-Run "patch_osm.py (로그 $runDir)" }
$stale = @(Select-String -Path (Join-Path $runDir 'patch_osm_py.log') -Pattern '건너뜀\(OSM 에 대상 없음\): (.+)' |
    ForEach-Object { $_.Matches[0].Groups[1].Value })
if ($stale.Count -gt 0) { Write-Warn "대상이 없어 건너뛴 OSM 오버라이드 $($stale.Count)개 — $($stale -join ', ')" }
foreach ($script in 'extract_entrances.py', 'extract_stations.py', 'extract_crossings.py', 'extract_rail.py') {
    if ((Invoke-Step $script { python "otp\$script" }) -ne 0) { Stop-Run "$script (로그 $runDir)" }
}
# 추출 결과가 백업보다 5% 넘게 줄면(빈 결과 등) 멈춘다. 출입구는 아래 빌드 수치로 본다. 이 0.95 와 아래 급감 비율(버스 노선
# 0.9, 출입구·정류장 0.95)은 측정 없이 정한 값이다(2026-11-28). 정상 갱신이 걸리면 그 달 변화량을 보고 다시 정한다.
foreach ($f in 'subway-stations.csv', 'crossings.csv', 'rail-ways.csv') {
    $now = Get-LineCount (Join-Path $data $f)
    $before = Get-LineCount (Join-Path $backupDir $f)
    if ($now -lt 0.95 * $before) { Stop-Run "$f 급감: $before → $now 줄" }
}

# 4. 시간표는 받기에 실패하거나 행이 이전의 90% 밑으로 줄면(키 만료로 빈 응답 등) 이전 파일로 이어 간다.
function Use-PreviousIfShrunk([int]$code, [string[]]$files, [string]$label) {
    $shrunk = $files | Where-Object { (Get-LineCount (Join-Path $data $_)) -lt 0.9 * (Get-LineCount (Join-Path $backupDir $_)) }
    if ($code -eq 0 -and -not $shrunk) { return }
    foreach ($f in $files) { Copy-Item (Join-Path $backupDir $f) $data -Force -ErrorAction SilentlyContinue }
    Write-Warn "$label 받기 실패 또는 행 급감(종료 코드 $code) — 이전 파일 사용"
}
$code = Invoke-Step 'fetch_metro_timetable.py' { python 'otp\fetch_metro_timetable.py' }
Use-PreviousIfShrunk $code @('seoul-metro-timetable.csv') '서울교통공사 시간표'
$code = Invoke-Step 'fetch_kric_timetable.py' { python 'otp\fetch_kric_timetable.py' }
Use-PreviousIfShrunk $code @('kric-stations.csv', 'kric-timetable.csv') '레일포털 시간표'

# 5. 버스 노선: 노선 목록은 새로 받고, 정류장·경로는 새 노선과 가장 오래 받은 노선부터 기능마다 $BusBudget 건까지 다시
#    받는다(하루 한도 — 위 BusBudget). 28일 -BusOnly 작업과 합쳐 전 노선을 받는다. 실패한 노선은 이전 파일을 쓴다.
Push-Location gtfs
$busCode = Invoke-Step 'gtfsgen_fetch' { go run ./cmd/gtfsgen fetch -budget $BusBudget }
Pop-Location
$fetchLog = Join-Path $runDir 'gtfsgen_fetch.log'
if ($busCode -ne 0) {
    Write-Warn "버스 노선 받기 실패(종료 코드 $busCode) — 그때까지 받은 노선만 새것이고 나머지는 이전 파일($fetchLog)"
}
# 다시 받아도 실패한 조회는 "  <노선>(<id>): <오류>"·"  <노선>(<id>) 경로: <오류>" 줄로 남는다(gtfsgen fetch -budget).
# 이전 파일도 없는 노선(새 노선)은 아래 GTFS 생성 경고로 다시 드러난다.
$left = @(Select-String -Path $fetchLog -Pattern '\(\d+\)( 경로)?: ' -Encoding UTF8)
if ($left.Count -gt 0) {
    Write-Warn "버스 노선 조회 $($left.Count)건 실패(이전 파일이 있는 노선은 그것을 씀, $fetchLog)"
}
$busDone = @(Select-String -Path $fetchLog -Pattern '^(정류장|경로) \d+건 조회' -Encoding UTF8 | ForEach-Object { $_.Line })
Write-Log "버스 노선: $($busDone -join ' / ')"

# 6. GTFS
Push-Location gtfs
$gtfsCode = Invoke-Step 'gtfsgen_build' { go run ./cmd/gtfsgen build }
Pop-Location
if ($gtfsCode -ne 0) { Stop-Run 'GTFS 생성' }
# Go·Python 출력·결과 파일은 UTF-8 이다. PowerShell 5.1 의 Get-Content 는 BOM 이 없으면 cp949 로 읽어 한글 패턴이 안 맞는다.
$report = Get-Content (Join-Path $runDir 'gtfsgen_build.log') -Raw -Encoding UTF8
# 이전 파일이 없는 노선(새 노선인데 받지 못함)은 빠지거나 직선 경로선이 된다.
foreach ($pattern in '정류장 캐시 없는 노선 \d+개', '노선 경로 캐시 없는 노선 \d+개') {
    $hit = [regex]::Match($report, $pattern)
    if ($hit.Success) { Write-Warn "GTFS 생성: $($hit.Value)" }
}
$busRoutes = [int]([regex]::Match($report, '버스 노선 (\d+)').Groups[1].Value)
$entrances = [int]([regex]::Match($report, '출입구 (\d+)\(').Groups[1].Value)
Copy-Item 'gtfs\out\seoul-gtfs.zip' (Join-Path $data 'seoul-gtfs.zip') -Force

# 7. 그래프
Push-Location otp
$graphCode = Invoke-Step 'otp_build' { & $java -Xmx8G -jar otp-shaded-2.10.0.jar --build --save . }
Pop-Location
if ($graphCode -ne 0) { Stop-Run 'OTP 그래프 빌드' }
$stops = [int](([regex]::Match((Get-Content (Join-Path $runDir 'otp_build.log') -Raw -Encoding UTF8),
                '\|Stops\|=([\d,]+)')).Groups[1].Value -replace ',', '')
Write-Log "버스 노선 $busRoutes, 출입구 $entrances, 정류장 $stops"
if ($busRoutes -le 0 -or $entrances -le 0 -or $stops -le 0) { Stop-Run '빌드 수치를 읽지 못했다(버스 노선·출입구·정류장)' }
if ($prev) {
    foreach ($pair in @(@('버스 노선', $busRoutes, $prev.busRoutes, 0.9), @('출입구', $entrances, $prev.entrances, 0.95),
            @('정류장', $stops, $prev.stops, 0.95))) {
        if ($pair[1] -lt $pair[2] * $pair[3]) { Stop-Run "$($pair[0]) 급감: $($pair[2]) → $($pair[1])" }
    }
}

# 8. 개발 OTP 에 올려 대표 OD 20쌍을 대조한다(ODsay 값은 docs/eval 의 최근 결과 재사용 — 호출 없음). OTP 는 따릉이 피드를
#    개발 api 에서 읽으므로 개발 postgres·api 가 꺼져 있으면 먼저 띄운다.
$devUp = Invoke-Compose '.env.dev' 'deploy/compose.dev.yml' @('up', '-d', 'postgres', 'api')
$devOtp = Invoke-Compose '.env.dev' 'deploy/compose.dev.yml' @('up', '-d', '--force-recreate', 'otp')
if ($devUp -ne 0 -or $devOtp -ne 0) { Stop-Run "개발 스택 띄우기(docker compose 종료 코드 $devUp/$devOtp)" $true $true }
if (-not (Wait-Health 'http://127.0.0.1:8082' 300)) { Stop-Run '개발 OTP 가 5분 안에 뜨지 않았다' $true $true }
Start-Sleep -Seconds 20 # OTP 가 첫 질의를 받기 전 따릉이 피드를 읽는 시간
$ref = Get-ChildItem 'docs\eval\*.json' | Sort-Object Name -Descending | Select-Object -First 1
# 대조일은 다음 수요일이고, 공휴일(지하철이 일요일 시간표)이면 그다음 수요일이다. 공휴일은 생성기 목록을 읽는다.
$holidays = @([regex]::Matches((Get-Content 'gtfs\internal\build\holidays.go' -Raw -Encoding UTF8), '"(20\d{6})"') |
    ForEach-Object { $_.Groups[1].Value })
if ($holidays.Count -eq 0) { Write-Warn '공휴일 목록(gtfs/internal/build/holidays.go)을 읽지 못했다 — 대조일이 공휴일일 수 있다' }
$wed = (Get-Date).AddDays(1)
while ($wed.DayOfWeek -ne 'Wednesday' -or $holidays -contains $wed.ToString('yyyyMMdd')) { $wed = $wed.AddDays(1) }
$before = @(Get-ChildItem 'docs\eval' -File | ForEach-Object Name)
Push-Location backend
$env:OTP_URL = 'http://127.0.0.1:8083'
$evalCode = Invoke-Step 'odcompare' { go run ./cmd/odcompare -at 08:30 -on $wed.ToString('yyyy-MM-dd') -ref $ref.FullName }
Remove-Item Env:OTP_URL
Pop-Location
$evalFiles = Get-ChildItem 'docs\eval' -File | Where-Object { $before -notcontains $_.Name }
foreach ($f in $evalFiles) { Move-Item $f.FullName (Join-Path $runDir "eval-$($f.Name)") }
$md = $evalFiles | Where-Object Extension -eq '.md' | Select-Object -First 1
if ($evalCode -ne 0 -or -not $md) { Stop-Run '정확도 대조 실행' $true $true }
$summary = Get-Content (Join-Path $runDir "eval-$($md.Name)") -Raw -Encoding UTF8
$m = [regex]::Match($summary, 'OD (\d+)쌍, 유효 (\d+)')
$top = [regex]::Match($summary, '상위 3개 안: (\d+)/(\d+)')
if (-not $m.Success -or -not $top.Success) { Stop-Run '정확도 대조 결과를 읽지 못했다' $true $true }
Write-Log "정확도 대조: OD $($m.Groups[1].Value) 유효 $($m.Groups[2].Value), 상위 3개 일치 $($top.Groups[1].Value)/$($top.Groups[2].Value)"
if ($m.Groups[1].Value -ne $m.Groups[2].Value -or [int]$top.Groups[1].Value -lt [int]$top.Groups[2].Value - 2) {
    Stop-Run '정확도 대조 기준 미달(경로 없는 OD 또는 상위 3개 일치가 2개 넘게 빠짐)' $true $true
}
# 개발 api 도 새 GTFS·횡단보도 파일을 읽게 다시 띄운다(api 는 기동 때 읽는다).
if ((Invoke-Compose '.env.dev' 'deploy/compose.dev.yml' @('restart', 'api')) -ne 0) {
    Stop-Run '개발 api 재시작' $true $true
}

# 9. 출구 번호 대조(보고서만, 실패해도 갱신은 이어 간다)
if ((Invoke-Step 'check_entrance_refs.py' { python 'otp\check_entrance_refs.py' --out (Join-Path $runDir 'entrance-check.md') }) -ne 0) {
    Write-Warn "출구 번호 대조 실패(로그 $runDir\check_entrance_refs_py.log)"
} else {
    Write-Log "출구 번호 대조: $((Get-Content (Join-Path $runDir 'check_entrance_refs_py.log') -Tail 1 -Encoding UTF8))"
}

# 10. 운영 교체: 운영 OTP 를 새 그래프로, api 둘은 새 GTFS·횡단보도 파일을 읽게 다시 띄운다.
if ($SkipProd) {
    Write-Log '운영 교체 건너뜀(-SkipProd)'
} else {
    $prodOtp = Invoke-Compose '.env' 'deploy/compose.yml' @('up', '-d', '--force-recreate', 'otp')
    $prodApi = Invoke-Compose '.env' 'deploy/compose.yml' @('restart', 'api')
    if ($prodOtp -ne 0 -or $prodApi -ne 0) {
        Stop-Run "운영 교체(docker compose 종료 코드 $prodOtp/$prodApi)" $true $true $true
    }
    if (-not (Wait-Health 'http://127.0.0.1:8081' 300)) { Stop-Run '운영이 5분 안에 다시 뜨지 않았다' $true $true $true }
    Write-Log '운영 교체 완료'
}

Set-Content (Join-Path $runDir 'done') 'ok'
@{ date = (Get-Date -Format 's'); busRoutes = $busRoutes; entrances = $entrances; stops = $stops; run = $runDir } |
    ConvertTo-Json | Set-Content $lastFile -Encoding utf8
Remove-OldRuns
Remove-Item $lock -ErrorAction SilentlyContinue
if ($script:warnings -gt 0) {
    Write-Log "갱신 완료(경고 $($script:warnings)개 — 위 '경고:' 줄)"
    exit 2
}
Write-Log '갱신 완료'
exit 0
