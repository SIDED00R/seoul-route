# 경로 데이터 갱신을 작업 스케줄러에 등록한다. 다시 실행하면 같은 이름의 작업을 새로 쓴다.
#   .\deploy\refresh\register-tasks.ps1
# - seoul-route 데이터 갱신: 매달 1일 14:00
# - seoul-route 버스 노선 받기: 매달 28일 14:00(하루 조회 한도 때문에 1일과 나눠 받는다)
# - seoul-route 데이터 갱신 복구: 로그온 5분 뒤
# 매달 작업은 그 시각에 PC 가 꺼져 있었으면 다음 로그온 뒤 돈다.
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$script = Join-Path $PSScriptRoot 'refresh_data.py'
$pythonw = (Get-Command pythonw).Source # 콘솔 창을 띄우지 않는 Python
$refreshTask = 'seoul-route 데이터 갱신'
$busTask = 'seoul-route 버스 노선 받기'
$recoverTask = 'seoul-route 데이터 갱신 복구'
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -ExecutionTimeLimit (New-TimeSpan -Hours 3) `
    -DontStopIfGoingOnBatteries -AllowStartIfOnBatteries

function New-RefreshAction([string]$option) {
    New-ScheduledTaskAction -Execute $pythonw -Argument "`"$script`" $option" -WorkingDirectory $root
}

# New-ScheduledTaskTrigger 에는 '매달' 이 없고 CIM 월간 트리거는 Set-ScheduledTask 가 거부한다. 한 번 등록한 작업의
# XML 에서 트리거만 바꿔 다시 등록한다.
function Register-Monthly([string]$name, [string]$option, [int]$day) {
    $once = New-ScheduledTaskTrigger -Once -At '14:00'
    Register-ScheduledTask -TaskName $name -Action (New-RefreshAction $option) -Trigger $once -Settings $settings `
        -Force | Out-Null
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
    Register-Monthly $refreshTask '' 1
    Register-Monthly $busTask '--bus-only' 28
    $logon = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
    $logon.Delay = 'PT5M' # Docker Desktop 이 뜰 시간
    Register-ScheduledTask -TaskName $recoverTask -Action (New-RefreshAction '--recover') -Trigger $logon `
        -Settings $settings -Force | Out-Null
} catch {
    foreach ($name in $refreshTask, $busTask, $recoverTask) {
        Unregister-ScheduledTask -TaskName $name -Confirm:$false -ErrorAction SilentlyContinue
    }
    Write-Host "등록 실패(셋 다 지움): $($_.Exception.Message)"
    exit 1
}
Write-Host "등록: '$refreshTask'(매달 1일 14:00), '$busTask'(매달 28일 14:00), '$recoverTask'(로그온 5분 뒤)"
