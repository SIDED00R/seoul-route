"""Windows 알림(토스트)을 띄운다."""

import os
import subprocess
from collections.abc import Sequence
from pathlib import Path
from xml.sax.saxutils import escape, quoteattr

from run_record import CREATION_FLAGS

# 알림은 등록된 앱 이름으로만 뜬다. PowerShell 의 이름을 빌리면 다른 도구의 알림에 묻히므로 이 갱신의 이름을 등록한다.
_SHOW_SCRIPT = r"""
$ErrorActionPreference = 'Stop'
$application = 'SeoulRoute.DataRefresh'
$key = "HKCU:\Software\Classes\AppUserModelId\$application"
if (-not (Test-Path $key)) { New-Item -Path $key -Force | Out-Null }
Set-ItemProperty -Path $key -Name DisplayName -Value $env:REFRESH_TOAST_APPLICATION_NAME
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom, ContentType = WindowsRuntime] | Out-Null
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml($env:REFRESH_TOAST_XML)
$toast = New-Object Windows.UI.Notifications.ToastNotification $xml
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($application).Show($toast)
"""


def show(title: str, lines: Sequence[str], log_path: Path) -> bool:
    """알림을 띄우고 성공 여부를 돌려준다. 알림은 알림 센터에 남고, 누르면 log_path 가 열린다."""
    texts = "".join(f"<text>{escape(line)}</text>" for line in (title, *lines))
    toast = (
        f'<toast activationType="protocol" launch={quoteattr(log_path.as_uri())} duration="long">'
        f'<visual><binding template="ToastGeneric">{texts}</binding></visual></toast>'
    )
    completed = subprocess.run(
        ["powershell.exe", "-NoProfile", "-NonInteractive", "-Command", _SHOW_SCRIPT],
        env={**os.environ, "REFRESH_TOAST_XML": toast, "REFRESH_TOAST_APPLICATION_NAME": "서울 길찾기 데이터 갱신"},
        capture_output=True,
        creationflags=CREATION_FLAGS,
    )
    return completed.returncode == 0
