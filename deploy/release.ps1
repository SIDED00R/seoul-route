# 현재 체크아웃으로 api 이미지를 빌드해 올리고 스모크로 확인한다.
#   .\deploy\release.ps1 prod
#   .\deploy\release.ps1 dev
param(
    [Parameter(Mandatory = $true)][ValidateSet('prod', 'dev')][string]$Environment,
    [switch]$SkipBackup # prod 배포 직전 DB 백업(backup_db.ps1)을 건너뛴다. Postgres 가 아직 없을 때만
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

# .env 파일에서 키 하나를 읽는다. Go 쪽 readEnvironmentFile(backend/internal/config/config.go)과 같게 첫 '=' 에서 한
# 번만 나누고 양끝 따옴표를 벗긴다.
function Read-EnvironmentFileValue([string]$Path, [string]$Key) {
    foreach ($line in Get-Content $Path) {
        $text = $line.Trim()
        if ($text -eq '' -or $text.StartsWith('#')) { continue }
        $separator = $text.IndexOf('=')
        if ($separator -lt 1 -or $text.Substring(0, $separator).Trim() -ne $Key) { continue }
        $value = $text.Substring($separator + 1).Trim()
        if ($value.Length -ge 2 -and $value[0] -eq $value[-1] -and $value[0] -in "'", '"') {
            $value = $value.Substring(1, $value.Length - 2)
        }
        return $value
    }
    throw "$Path 에 $Key 가 없습니다"
}

# 이미지에 박는 커밋과 빌드 내용이 어긋나지 않게 추적 안 된 파일까지 막는다.
$dirty = git status --porcelain
if ($dirty) {
    Write-Host "중단: 커밋되지 않은 변경(추적 안 된 파일 포함)이 있습니다. 커밋하거나 되돌린 뒤 배포하세요." -ForegroundColor Red
    $dirty | ForEach-Object { Write-Host "  $_" }
    exit 1
}
# /health 의 version 으로 나간다. 스모크가 체크아웃과 견줘 다른 트리에서 빌드한 이미지를 잡는다.
$env:GIT_SHA = (git rev-parse --short HEAD).Trim()
$branch = (git rev-parse --abbrev-ref HEAD).Trim()

if ($Environment -eq 'prod') {
    $environmentFile = '.env'; $compose = 'deploy/compose.yml'; $url = 'http://localhost:8081'
} else {
    $environmentFile = '.env.dev'; $compose = 'deploy/compose.dev.yml'; $url = 'http://localhost:8082'
}
if (-not (Test-Path $environmentFile)) { Write-Host "중단: $environmentFile 없음" -ForegroundColor Red; exit 1 }

Write-Host "== $Environment 배포: $branch @ $env:GIT_SHA → $url"
# 마이그레이션은 api 기동 때 자동 적용되고 되돌리는 기능이 없으므로 운영은 배포 직전에 백업을 뜬다.
if ($Environment -eq 'prod' -and -not $SkipBackup) {
    & "$PSScriptRoot\backup_db.ps1"
    if ($LASTEXITCODE -ne 0) {
        Write-Host "중단: 배포 전 DB 백업 실패(Postgres 가 아직 없으면 -SkipBackup)" -ForegroundColor Red
        exit 1
    }
}
docker compose --env-file $environmentFile -f $compose up -d --build api
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

# 기동 대기: /health 가 200 이 될 때까지(최대 60초). OTP 는 이미 떠 있다는 전제(api 만 재생성).
$ok = $false
for ($i = 0; $i -lt 30; $i++) {
    Start-Sleep -Seconds 2
    try {
        $response = Invoke-WebRequest -Uri "$url/health" -UseBasicParsing -TimeoutSec 5
        if ($response.StatusCode -eq 200) { $ok = $true; break }
    } catch { continue } # 아직 뜨는 중이다
}
if (-not $ok) {
    Write-Host "중단: $url/health 가 60초 안에 200 이 되지 않았습니다" -ForegroundColor Red
    docker compose --env-file $environmentFile -f $compose logs --tail 30 api
    exit 1
}

# 개발 스택은 devtoken 을 받아 인증 경로·경로 탐색까지 스모크한다(개발 DB 에 smoke 사용자 1명 생김).
$token = ''
if ($Environment -eq 'dev') {
    Push-Location backend
    # devtoken 은 config.Load() 로 레포 루트 .env(운영)를 읽으므로 개발 DB 와 개발 JWT_SECRET 을 환경변수로 덮어쓴다
    # (환경변수가 .env 보다 우선). 호출한 셸의 값은 되돌린다.
    $previousDatabaseUrl = $env:DATABASE_URL
    $previousJwtSecret = $env:JWT_SECRET
    try {
        $env:DATABASE_URL = 'postgres://seoul:seoul@localhost:5433/seoul_route?sslmode=disable'
        # 지금 폴더가 backend 라 절대경로로 준다.
        $env:JWT_SECRET = Read-EnvironmentFileValue -Path (Join-Path $root $environmentFile) -Key 'JWT_SECRET'
        $output = go run ./cmd/devtoken smoke
        if ($LASTEXITCODE -ne 0 -or -not $output) { throw "devtoken 실패(exit $LASTEXITCODE)" }
        $token = "$output".Trim()
    } finally {
        $env:DATABASE_URL = $previousDatabaseUrl
        $env:JWT_SECRET = $previousJwtSecret
        Pop-Location
    }
}
& bash deploy/smoke.sh $url $token
$smoke = $LASTEXITCODE
if ($smoke -ne 0) { Write-Host "배포는 됐지만 스모크 실패 — 위 FAIL 줄을 보고 고치거나 이전 커밋으로 다시 배포하세요." -ForegroundColor Red }
exit $smoke
