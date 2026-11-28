# 경로 데이터 갱신(이슈 #189): OSM·지하철 시간표·버스 노선을 새로 받아 GTFS·OTP 그래프를 다시 만들고, 개발 OTP 에서
# 검사를 통과하면 운영 OTP·api 를 새 데이터로 다시 띄운다. 검사에 실패하면 받기 전 파일로 되돌리고 운영은 그대로 둔다.
#   .\deploy\refresh-data.ps1              # 한 번 실행(운영 교체까지)
#   .\deploy\refresh-data.ps1 -SkipProd    # 개발 OTP 검사까지만(운영 OTP·api 는 그대로, 디스크의 데이터는 새것으로 남는다)
#   .\deploy\refresh-data.ps1 -Register    # 작업 스케줄러 등록(매달 1일 14:00, 그때 PC 가 꺼져 있었으면 켜진 뒤)
# 기록: otp/refresh/<시각>/ — refresh.log, 받기 전 파일(backup/), 정확도 대조(eval-*), 출구 번호 대조(entrance-check.md).
# 최근 $KeepRuns 개만 남긴다. 성공한 실행의 수치는 otp/refresh/last-success.json 에 남아 다음 실행의 급감 검사 기준이 된다.
param(
    [switch]$Register,
    [switch]$SkipProd,
    [int]$KeepRuns = 2
)
$ErrorActionPreference = 'Continue' # 네이티브 명령은 단계마다 $LASTEXITCODE 로 본다
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
# Go·Python 출력(UTF-8)의 한글 수치 줄을 읽어 검사하므로 콘솔 인코딩을 맞춘다. PowerShell 5.1 기본은 cp949 다.
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$env:PYTHONIOENCODING = 'utf-8'

if ($Register) {
    $arg = "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$PSCommandPath`""
    $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $arg -WorkingDirectory $root
    $monthly = New-ScheduledTaskTrigger -Once -At '14:00' # 아래에서 매달 1일로 바꾼다
    $settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -ExecutionTimeLimit (New-TimeSpan -Hours 3) `
        -DontStopIfGoingOnBatteries -AllowStartIfOnBatteries
    $task = Register-ScheduledTask -TaskName 'seoul-route 데이터 갱신' -Action $action -Trigger $monthly `
        -Settings $settings -Force -ErrorAction Stop
    # PowerShell 의 New-ScheduledTaskTrigger 에는 '매달' 이 없어 CIM 트리거로 바꿔 끼운다(매달 1일 14:00).
    $class = Get-CimClass -Namespace Root/Microsoft/Windows/TaskScheduler -ClassName MSFT_TaskMonthlyTrigger
    $trigger = New-CimInstance -CimClass $class -ClientOnly
    $trigger.DaysOfMonth = @(1)
    $trigger.MonthsOfYear = 4095 # 1~12월 비트
    $trigger.StartBoundary = (Get-Date -Day 1 -Hour 14 -Minute 0 -Second 0).AddMonths(1).ToString('s')
    $trigger.Enabled = $true
    $task.Triggers = @($trigger)
    Set-ScheduledTask -InputObject $task -ErrorAction Stop | Out-Null
    Write-Host "등록: 작업 스케줄러 'seoul-route 데이터 갱신' (매달 1일 14:00, 놓치면 켜진 뒤 바로)"
    exit 0
}

$runDir = Join-Path $root "otp\refresh\$(Get-Date -Format 'yyyyMMdd-HHmmss')"
$backupDir = Join-Path $runDir 'backup'
New-Item -ItemType Directory -Force -Path $backupDir | Out-Null
$log = Join-Path $runDir 'refresh.log'
function Write-Log([string]$msg) {
    $line = "$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss') $msg"
    try { Add-Content -Path $log -Value $line -Encoding UTF8 -ErrorAction Stop } catch {} # 다른 프로그램이 열어 둬도 갱신은 이어 간다
    Write-Host $line
}

# 한 번에 하나만 돈다.
$lock = Join-Path $root 'otp\refresh\.lock'
if (Test-Path $lock) {
    $owner = Get-Content $lock -ErrorAction SilentlyContinue
    if ($owner -and (Get-Process -Id $owner -ErrorAction SilentlyContinue)) { Write-Log "중단: 다른 갱신이 돌고 있다(PID $owner)"; exit 1 }
}
Set-Content -Path $lock -Value $PID

$java = if ($env:JAVA25) { $env:JAVA25 } else { "$env:USERPROFILE\tools\jdk-25.0.4.1+1\bin\java.exe" }
$data = Join-Path $root 'otp\data'
# 받거나 다시 만드는 파일. 실패하면 이것들을 되돌린다(원본 남한 OSM 은 받기가 성공했을 때만 바꾼다).
$tracked = @('seoul.osm.pbf', 'subway-entrances.csv', 'subway-stations.csv', 'crossings.csv', 'rail-ways.csv',
    'seoul-metro-timetable.csv', 'kric-stations.csv', 'kric-timetable.csv', 'seoul-gtfs.zip')
$busCache = Join-Path $root 'gtfs\cache'
$busCachePrev = Join-Path $root 'gtfs\cache.prev'

function Restore-Backup {
    foreach ($f in $tracked) {
        $b = Join-Path $backupDir $f
        if (Test-Path $b) { Copy-Item $b (Join-Path $data $f) -Force }
    }
    if (Test-Path (Join-Path $backupDir 'graph.obj')) { Copy-Item (Join-Path $backupDir 'graph.obj') (Join-Path $root 'otp\graph.obj') -Force }
    if (Test-Path (Join-Path $backupDir 'gtfs-out.zip')) {
        Copy-Item (Join-Path $backupDir 'gtfs-out.zip') (Join-Path $root 'gtfs\out\seoul-gtfs.zip') -Force
    }
    if (Test-Path $busCachePrev) {
        if (Test-Path $busCache) { Remove-Item $busCache -Recurse -Force }
        Rename-Item $busCachePrev 'cache'
    }
}

function Stop-Run([string]$why, [bool]$restore = $true, [bool]$devTouched = $false, [bool]$prodTouched = $false) {
    Write-Log "실패: $why"
    if ($restore) {
        Restore-Backup
        Write-Log '받기 전 파일로 되돌림'
        if ($devTouched) {
            docker compose --env-file .env.dev -f deploy/compose.dev.yml up -d --force-recreate otp 2>&1 | Out-Null
            docker compose --env-file .env.dev -f deploy/compose.dev.yml restart api 2>&1 | Out-Null
            Write-Log '개발 OTP·api 를 이전 데이터로 다시 띄움'
        }
        if ($prodTouched) {
            docker compose --env-file .env -f deploy/compose.yml up -d --force-recreate otp 2>&1 | Out-Null
            docker compose --env-file .env -f deploy/compose.yml restart api 2>&1 | Out-Null
            Write-Log '운영 OTP·api 를 이전 데이터로 다시 띄움'
        }
    }
    Remove-Item $lock -ErrorAction SilentlyContinue
    exit 1
}

function Invoke-Step([string]$name, [scriptblock]$block) {
    Write-Log "== $name"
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

Write-Log "갱신 시작 → $runDir"
docker info 2>&1 | Out-Null
if ($LASTEXITCODE -ne 0) { Stop-Run 'Docker 가 꺼져 있다' $false }

# 1. 백업
foreach ($f in $tracked) { if (Test-Path (Join-Path $data $f)) { Copy-Item (Join-Path $data $f) $backupDir } }
Copy-Item (Join-Path $root 'otp\graph.obj') (Join-Path $backupDir 'graph.obj')
if (Test-Path 'gtfs\out\seoul-gtfs.zip') { Copy-Item 'gtfs\out\seoul-gtfs.zip' (Join-Path $backupDir 'gtfs-out.zip') }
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
if ($stale.Count -gt 0) { Write-Log "경고: 대상이 없어 건너뛴 OSM 오버라이드 $($stale.Count)개 — $($stale -join ', ')" }
foreach ($script in 'extract_entrances.py', 'extract_stations.py', 'extract_crossings.py', 'extract_rail.py') {
    if ((Invoke-Step $script { python "otp\$script" }) -ne 0) { Stop-Run "$script (로그 $runDir)" }
}

# 4. 시간표는 받기에 실패하거나 행이 이전의 90% 밑으로 줄면(키 만료로 빈 응답 등) 이전 파일로 이어 간다.
function Get-LineCount([string]$path) {
    if (-not (Test-Path $path)) { return 0 }
    $n = 0
    foreach ($chunk in Get-Content $path -ReadCount 10000) { $n += $chunk.Count }
    return $n
}
function Use-PreviousIfShrunk([int]$code, [string[]]$files, [string]$label) {
    $shrunk = $files | Where-Object { (Get-LineCount (Join-Path $data $_)) -lt 0.9 * (Get-LineCount (Join-Path $backupDir $_)) }
    if ($code -eq 0 -and -not $shrunk) { return }
    foreach ($f in $files) { Copy-Item (Join-Path $backupDir $f) $data -Force -ErrorAction SilentlyContinue }
    Write-Log "경고: $label 받기 실패 또는 행 급감(종료 코드 $code) — 이전 파일 사용"
}
$code = Invoke-Step 'fetch_metro_timetable.py' { python 'otp\fetch_metro_timetable.py' }
Use-PreviousIfShrunk $code @('seoul-metro-timetable.csv') '서울교통공사 시간표'
$code = Invoke-Step 'fetch_kric_timetable.py' { python 'otp\fetch_kric_timetable.py' }
Use-PreviousIfShrunk $code @('kric-stations.csv', 'kric-timetable.csv') '레일포털 시간표'

# 5. 버스 노선: 캐시를 비우고 새로 받는다. 실패하면 이전 캐시로 이어 간다.
if (Test-Path $busCachePrev) { Remove-Item $busCachePrev -Recurse -Force }
Rename-Item $busCache 'cache.prev'
Push-Location gtfs
$busCode = Invoke-Step 'gtfsgen_fetch' { go run ./cmd/gtfsgen fetch }
Pop-Location
if ($busCode -ne 0) {
    if (Test-Path $busCache) { Remove-Item $busCache -Recurse -Force }
    Rename-Item $busCachePrev 'cache'
    Write-Log '경고: 버스 노선 받기 실패 — 이전 캐시 사용'
}

# 6. GTFS
Push-Location gtfs
$gtfsCode = Invoke-Step 'gtfsgen_build' { go run ./cmd/gtfsgen build }
Pop-Location
if ($gtfsCode -ne 0) { Stop-Run 'GTFS 생성' }
# Go·Python 출력·결과 파일은 UTF-8 이다. PowerShell 5.1 의 Get-Content 는 BOM 이 없으면 cp949 로 읽어 한글 패턴이 안 맞는다.
$report = Get-Content (Join-Path $runDir 'gtfsgen_build.log') -Raw -Encoding UTF8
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

# 8. 개발 OTP 에 올려 대표 OD 20쌍을 대조한다(ODsay 값은 docs/eval 의 최근 결과 재사용 — 호출 없음).
docker compose --env-file .env.dev -f deploy/compose.dev.yml up -d --force-recreate otp 2>&1 | Out-Null
if (-not (Wait-Health 'http://127.0.0.1:8082' 300)) { Stop-Run '개발 OTP 가 5분 안에 뜨지 않았다' $true $true }
Start-Sleep -Seconds 20 # OTP 가 첫 질의를 받기 전 따릉이 피드를 읽는 시간
$ref = Get-ChildItem 'docs\eval\*.json' | Sort-Object Name -Descending | Select-Object -First 1
$wed = (Get-Date).AddDays(1)
while ($wed.DayOfWeek -ne 'Wednesday') { $wed = $wed.AddDays(1) }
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
docker compose --env-file .env.dev -f deploy/compose.dev.yml restart api 2>&1 | Out-Null

# 9. 출구 번호 대조(보고서만, 실패해도 갱신은 이어 간다)
if ((Invoke-Step 'check_entrance_refs.py' { python 'otp\check_entrance_refs.py' --out (Join-Path $runDir 'entrance-check.md') }) -ne 0) {
    Write-Log '경고: 출구 번호 대조 실패'
} else {
    Write-Log "출구 번호 대조: $((Get-Content (Join-Path $runDir 'check_entrance_refs_py.log') -Tail 1 -Encoding UTF8))"
}

# 10. 운영 교체: 운영 OTP 를 새 그래프로, api 둘은 새 GTFS·횡단보도 파일을 읽게 다시 띄운다.
if ($SkipProd) {
    Write-Log '운영 교체 건너뜀(-SkipProd)'
} else {
    docker compose --env-file .env -f deploy/compose.yml up -d --force-recreate otp 2>&1 | Out-Null
    docker compose --env-file .env -f deploy/compose.yml restart api 2>&1 | Out-Null
    if (-not (Wait-Health 'http://127.0.0.1:8081' 300)) { Stop-Run '운영이 5분 안에 다시 뜨지 않았다' $true $true $true }
    Write-Log '운영 교체 완료'
}

if (Test-Path $busCachePrev) { Remove-Item $busCachePrev -Recurse -Force }
@{ date = (Get-Date -Format 's'); busRoutes = $busRoutes; entrances = $entrances; stops = $stops; run = $runDir } |
    ConvertTo-Json | Set-Content $lastFile -Encoding utf8
Get-ChildItem (Join-Path $root 'otp\refresh') -Directory | Sort-Object Name -Descending | Select-Object -Skip $KeepRuns |
    ForEach-Object { Remove-Item $_.FullName -Recurse -Force }
Remove-Item $lock -ErrorAction SilentlyContinue
Write-Log '갱신 완료'
exit 0
