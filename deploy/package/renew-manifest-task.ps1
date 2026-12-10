# Registers the weekly renewal of the release manifest (audit V1, 8.1) as a
# Windows scheduled task of the current user, on the computer that holds the
# release key. The manifest lives 30 days: renewed each week, a missed week or
# two changes nothing, and pfclub mails the owners a week before it expires.
#
#   powershell -ExecutionPolicy Bypass -File deploy/package/renew-manifest-task.ps1
#
# A run missed while the computer was off happens at the next start
# (StartWhenAvailable). What it said goes to ~/.protoflix/renew-manifest.log.
# Run it again after moving the repository; -Remove takes the task away.
param([switch]$Remove)
$ErrorActionPreference = 'Stop'
$name = 'ProtoFlix renew-manifest'
if ($Remove) {
	Unregister-ScheduledTask -TaskName $name -Confirm:$false
	return
}
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$bash = Join-Path ${env:ProgramFiles} 'Git\bin\bash.exe'
if (-not (Test-Path $bash)) { throw "Git Bash not found at $bash" }
$log = Join-Path $HOME '.protoflix\renew-manifest.log'
$unix = $root -replace '\\', '/'
$cmd = "cd '$unix' && { date; sh deploy/package/renew-manifest.sh; echo exit `$?; } >> ~/.protoflix/renew-manifest.log 2>&1"
$action = New-ScheduledTaskAction -Execute $bash -Argument "-lc `"$cmd`""
$trigger = New-ScheduledTaskTrigger -Weekly -DaysOfWeek Monday -At 10am
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -RunOnlyIfNetworkAvailable -ExecutionTimeLimit (New-TimeSpan -Minutes 30)
Register-ScheduledTask -TaskName $name -Action $action -Trigger $trigger -Settings $settings -Force | Out-Null
Write-Output "registered '$name': Mondays 10:00, log $log"
