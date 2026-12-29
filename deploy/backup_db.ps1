# 운영 Postgres 를 덤프해 호스트 백업 폴더에 최근 $Keep 개만 남긴다. 복구와 복구 연습: docs/db-backup.md
#   .\deploy\backup_db.ps1
param(
    [string]$Directory = "$env:USERPROFILE\seoul-route-db-backup", # Docker 데이터(D:)와 다른 디스크(C:)다
    [int]$Keep = 14,
    [switch]$Register # 백업하지 않고 작업 스케줄러에 등록한다(로그인 5분 뒤, 매일 21:00)
)
# 네이티브 명령은 줄마다 $LASTEXITCODE 로 본다.
$ErrorActionPreference = 'Continue'
$container = 'deploy-postgres-1'

if ($Register) {
    $arguments = '-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden ' +
        "-File `"$PSCommandPath`" -Directory `"$Directory`" -Keep $Keep"
    $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $arguments
    $logon = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
    $logon.Delay = 'PT5M' # Docker Desktop 이 뜰 시간
    $daily = New-ScheduledTaskTrigger -Daily -At '21:00'
    $settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -ExecutionTimeLimit (New-TimeSpan -Minutes 10)
    Register-ScheduledTask -TaskName 'seoul-route DB 백업' -Action $action -Trigger $logon, $daily `
        -Settings $settings -Force -ErrorAction Stop | Out-Null
    Write-Host "등록: 작업 스케줄러 'seoul-route DB 백업' (로그인 5분 뒤, 매일 21:00) → $Directory"
    exit 0
}

New-Item -ItemType Directory -Force -Path $Directory | Out-Null
$log = Join-Path $Directory 'backup.log'
function Write-Log([string]$message) {
    $line = "$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss') $message"
    Add-Content -Path $log -Value $line -Encoding UTF8
    Write-Host $line
}

$state = docker inspect -f '{{.State.Health.Status}}' $container 2>$null
if ($LASTEXITCODE -ne 0 -or $state -ne 'healthy') { Write-Log "건너뜀: $container 가 healthy 가 아님($state)"; exit 1 }

$name = "seoul_route-$(Get-Date -Format 'yyyyMMdd-HHmmss').dump"
$containerPath = "/tmp/$name"
docker exec $container pg_dump -U seoul -Fc -f $containerPath seoul_route
if ($LASTEXITCODE -ne 0) { docker exec $container rm -f $containerPath | Out-Null; Write-Log '실패: pg_dump'; exit 1 }
# 목차(TOC)를 읽지 못하는 덤프를 거른다. 데이터 부분이 잘린 덤프는 이 검사를 통과한다.
docker exec $container pg_restore -l $containerPath | Out-Null
if ($LASTEXITCODE -ne 0) { docker exec $container rm -f $containerPath | Out-Null; Write-Log '실패: 덤프 목록 검사'; exit 1 }
$backupPath = Join-Path $Directory $name
docker cp "${container}:$containerPath" $backupPath | Out-Null
$copyExitCode = $LASTEXITCODE
docker exec $container rm -f $containerPath | Out-Null
if ($copyExitCode -ne 0) {
    Remove-Item $backupPath -ErrorAction SilentlyContinue # 받다 만 파일이 정상 백업으로 남지 않게 한다
    Write-Log '실패: docker cp'
    exit 1
}
Write-Log "완료: $name ($([math]::Round((Get-Item $backupPath).Length / 1KB)) KB)"

Get-ChildItem $Directory -Filter 'seoul_route-*.dump' | Sort-Object Name -Descending | Select-Object -Skip $Keep |
    ForEach-Object { Remove-Item $_.FullName; Write-Log "삭제(보관 $Keep 개 초과): $($_.Name)" }
exit 0
