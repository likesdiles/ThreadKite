param([ValidateSet("install","pair","check","start","stop")][string]$Mode = "install")
$ErrorActionPreference = "Stop"
$Identity = [System.Security.Principal.WindowsIdentity]::GetCurrent()
$Name = "Threadline-" + $Identity.User.Value
$Dir = Join-Path $env:LOCALAPPDATA "Threadline\Resident"
$ProfileDir = Join-Path $env:APPDATA "Threadline\Resident"
$Exe = Join-Path $Dir "threadline.exe"
$Source = Join-Path $PSScriptRoot "threadline.exe"
if ($Mode -eq "pair" -or $Mode -eq "check") { & $Exe -resident $Mode; exit $LASTEXITCODE }
$Old = Get-ScheduledTask -TaskName $Name -ErrorAction SilentlyContinue
if ($Old -and ($Old.Actions.Execute -ne $Exe -or $Old.Actions.Arguments -ne "-resident start")) {
    throw "A different task already uses this name."
}
if ($Mode -eq "stop") {
    Disable-ScheduledTask -TaskName $Name | Out-Null
    Stop-ScheduledTask -TaskName $Name
    exit
}
if ($Mode -eq "start") {
    Enable-ScheduledTask -TaskName $Name | Out-Null
    Start-ScheduledTask -TaskName $Name
    exit
}
Get-Command codex -ErrorAction Stop | Out-Null
foreach ($Folder in @($Dir,$ProfileDir)) {
    if (!(Test-Path -LiteralPath $Folder)) {
        New-Item -ItemType Directory -Path $Folder -Force | Out-Null
        $Acl = Get-Acl -LiteralPath $Folder
        $Acl.SetAccessRuleProtection($true,$false)
        $Acl.SetOwner($Identity.User)
        $Rule = New-Object System.Security.AccessControl.FileSystemAccessRule($Identity.User, "FullControl", "ContainerInherit,ObjectInherit", "None", "Allow")
        $Acl.SetAccessRule($Rule)
        Set-Acl -LiteralPath $Folder -AclObject $Acl
    }
    if ((Get-Item -LiteralPath $Folder).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Unsafe install directory." }
}
if (!(Test-Path -LiteralPath (Join-Path $ProfileDir "profile.json"))) {
    $Project = Read-Host "Authorized local project directory"
    if (!$Project) { throw "Choose one project." }
    $Site = Read-Host "Station file (Enter for LAN)"
    $Ports = Read-Host "Preview ports e.g. 5173,8080 (Enter to skip)"
    $Setup = @("-resident","setup","-project",$Project)
    if ($Site) { $Setup += @("-site",$Site) }
    if ($Ports) { $Setup += @("-ports",$Ports) }
    & $Source @Setup
    if ($LASTEXITCODE) { throw "Failed to save settings." }
}
& $Source -resident check
if ($LASTEXITCODE) { throw "Please check Codex CLI." }
if ($Old) {
    Stop-ScheduledTask -TaskName $Name
    Start-Sleep -Seconds 2
}
Copy-Item -LiteralPath $Source -Destination $Exe -Force
$Apk = Join-Path $PSScriptRoot "ThreadKite-android.apk"
if (Test-Path -LiteralPath $Apk) { Copy-Item -LiteralPath $Apk -Destination $Dir -Force }
$Action = New-ScheduledTaskAction -Execute $Exe -Argument "-resident start" -WorkingDirectory $Dir
$Trigger = New-ScheduledTaskTrigger -AtLogOn -User $Identity.Name
$Principal = New-ScheduledTaskPrincipal -UserId $Identity.Name -LogonType Interactive -RunLevel Limited
$Options = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 100 -RestartInterval (New-TimeSpan -Minutes 1) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -MultipleInstances IgnoreNew
Register-ScheduledTask -TaskName $Name -Description "ThreadKite Codex agent" -Action $Action -Trigger $Trigger -Principal $Principal -Settings $Options -Force | Out-Null
Start-ScheduledTask -TaskName $Name
Start-Sleep -Seconds 3
if ((Get-ScheduledTask -TaskName $Name).State -ne "Running") { throw "Check the task and your network." }
& $Exe -resident pair
exit $LASTEXITCODE
