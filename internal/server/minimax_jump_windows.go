package server

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Run UI Automation out of process. A hung provider cannot block Orbit indefinitely.
// No title, path or user input is interpolated into PowerShell source.
const miniJumpScript = `
$ErrorActionPreference='Stop'
$title=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String([Console]::ReadLine()))
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$proc=@(Get-Process 'MiniMax Code' | Where-Object {$_.MainWindowHandle -ne 0 -and $_.MainWindowTitle -eq 'MiniMax Code'})
if($proc.Count -ne 1){exit 3}
$u=[System.Windows.Automation.AutomationElement]
$root=$u::FromHandle($proc[0].MainWindowHandle)
$cond=New-Object System.Windows.Automation.PropertyCondition($u::NameProperty,$title)
function Find-MiniRow {
 $root.FindAll([System.Windows.Automation.TreeScope]::Descendants,$cond) | Where-Object {
 $_.Current.ClassName -match '^mavis-sidebar-item ' -and $_.Current.ControlType -eq [System.Windows.Automation.ControlType]::Button -and $_.Current.Name -ceq $title
 }
}
$rows=@(Find-MiniRow)
if($rows.Count -ne 1){exit 4}
if($rows[0].Current.ClassName -notmatch ' bg-bg_interaction_tertiary_hover( |$)'){
 $rows[0].GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
}
for($i=0;$i -lt 12;$i++){
 Start-Sleep -Milliseconds 120
 $items=@($root.FindAll([System.Windows.Automation.TreeScope]::Descendants,$cond))
 $selected=@($items | Where-Object {$_.Current.ClassName -match '^mavis-sidebar-item .* bg-bg_interaction_tertiary_hover( |$)'})
 $heading=@($items | Where-Object {$_.Current.ClassName -match 'desktop-text-ui-body-strong' -and $_.Current.ControlType -eq [System.Windows.Automation.ControlType]::Button})
 if($selected.Count -eq 1 -and $heading.Count -eq 1){exit 0}
}
exit 5
`

func jumpMiniMax(title string) bool {
	if strings.TrimSpace(title) == "" || len(title) > 2048 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if !filepath.IsAbs(exe) {
		return false
	}
	cmd := exec.CommandContext(ctx, exe, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", miniJumpScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString([]byte(title)) + "\n")
	return cmd.Run() == nil
}
