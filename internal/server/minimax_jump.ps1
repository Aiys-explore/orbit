# The only user data is UTF-8 JSON on stdin. All actions stay inside one window.
$ErrorActionPreference='Stop'
$target=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String([Console]::ReadLine())) | ConvertFrom-Json
$title=$target.Title
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$proc=@(Get-Process 'MiniMax Code' | Where-Object {$_.MainWindowHandle -ne 0 -and $_.MainWindowTitle -eq 'MiniMax Code'})
if($proc.Count -ne 1){exit 3}
$u=[System.Windows.Automation.AutomationElement]
$root=$u::FromHandle($proc[0].MainWindowHandle)
$scope=[System.Windows.Automation.TreeScope]::Descendants
$button=[System.Windows.Automation.ControlType]::Button
$named=New-Object System.Windows.Automation.PropertyCondition($u::NameProperty,$title)
function Find-MiniType($parent,$type){
    $cond=New-Object System.Windows.Automation.PropertyCondition($u::ControlTypeProperty,$type)
    $parent.FindAll($scope,$cond)
}
function Assert-MiniWindow {
    $focused=$u::FocusedElement
    if(!$focused -or $focused.Current.ProcessId -ne $root.Current.ProcessId){exit 17}
}
function Invoke-MiniControl($el){
    Assert-MiniWindow
    if(!$el.Current.IsEnabled){exit 6}
    $el.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
}
function Get-MiniRows {
    $root.FindAll($scope,$named) | Where-Object {
        $_.Current.ControlType -eq $button -and $_.Current.ClassName -match '^mavis-sidebar-item w-full flex '
    }
}
function Test-MiniSelected($row){
    $row.Current.ClassName -match ' bg-bg_interaction_tertiary_hover( |$)'
}
function Confirm-MiniJump {
    for($i=0;$i -lt 16;$i++){
        Start-Sleep -Milliseconds 115
        $rows=@(Get-MiniRows)
        $heads=@($root.FindAll($scope,$named) | Where-Object {
            $_.Current.ControlType -eq $button -and $_.Current.ClassName -match 'desktop-text-ui-body-strong'
        })
        if($rows.Count -eq 1 -and (Test-MiniSelected $rows[0]) -and $heads.Count -eq 1 -and !(Get-MiniSearch)){exit 0}
    }
    exit 5
}
function Open-MiniRow {
    $rows=@(Get-MiniRows)
    if($rows.Count -gt 1){exit 4}
    if($rows.Count -eq 1){
        if(!(Test-MiniSelected $rows[0])){Invoke-MiniControl $rows[0]}
        Confirm-MiniJump
    }
}
function Get-MiniSearch {
    $cond=New-Object System.Windows.Automation.OrCondition(
        (New-Object System.Windows.Automation.PropertyCondition($u::NameProperty,'全局搜索')),
        (New-Object System.Windows.Automation.PropertyCondition($u::NameProperty,'Global search')),
        (New-Object System.Windows.Automation.PropertyCondition($u::NameProperty,'搜索任务')),
        (New-Object System.Windows.Automation.PropertyCondition($u::NameProperty,'Search tasks')))
    $root.FindAll($scope,$cond) | Where-Object {$_.Current.ClassName -match '^mavis-task-search-surface '}
}
# Allow the initial foreground change to settle. Never steal focus back.
for($i=0;$i -lt 5;$i++){
    $focused=$u::FocusedElement
    if($focused -and $focused.Current.ProcessId -eq $root.Current.ProcessId){break}
    Start-Sleep -Milliseconds 65
}
Assert-MiniWindow
if(@(Get-MiniSearch).Count){exit 7}
Open-MiniRow
if(!$target.Directory){exit 4}
$buttons=@(Find-MiniType $root $button)
$headers=@($buttons | Where-Object {
    $_.Current.ClassName -match ' group/project-header ' -and
    $_.Current.Name.EndsWith(', '+$target.Directory,[StringComparison]::OrdinalIgnoreCase)
})
$projects=@($target.Project)
if($headers.Count -eq 1){
    # The search list can display the workspace basename instead of its
    # renamed label. Require the exact display name + path in the sidebar.
    if($headers[0].Current.Name -eq ($target.Project+', '+$target.Directory)){
        $folder=[IO.Path]::GetFileName($target.Directory.TrimEnd('\','/'))
        if($folder -and $folder -cne $target.Project){$projects+=$folder}
    }
    $header=$headers[0]
    $pattern=$null
    if($header.TryGetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern,[ref]$pattern) -and
        $pattern.Current.ExpandCollapseState -eq [System.Windows.Automation.ExpandCollapseState]::Collapsed){
        Assert-MiniWindow
        $pattern.Expand()
        for($i=0;$i -lt 7;$i++){Start-Sleep -Milliseconds 120;Open-MiniRow}
        $buttons=@(Find-MiniType $root $button)
    }
}
# Never send keys, overwrite an existing search, or use the clipboard.
if(!$target.Project -or $title.Length -gt 240 -or $title -match '[\x00-\x1f]'){exit 4}
$triggers=@($buttons | Where-Object {
    $_.Current.Name -cin @('搜索','Search') -and $_.Current.ClassName -match '(^| )mavis-sidebar-item |^select-none flex items-center justify-center rounded-lg text-text_default_tertiary '
})
if($triggers.Count -ne 1 -or @(Get-MiniSearch).Count){exit 7}
Invoke-MiniControl $triggers[0]
for($i=0;$i -lt 12;$i++){
    Start-Sleep -Milliseconds 100
    $dialogs=@(Get-MiniSearch)
    if($dialogs.Count -eq 1){break}
}
if($dialogs.Count -ne 1){exit 18}
$dialog=$dialogs[0]
function Get-MiniInput {
    $edits=@(Find-MiniType $dialog ([System.Windows.Automation.ControlType]::Edit))
    if(!$edits.Count){return}
    if($edits.Count -ne 1 -or $edits[0].Current.IsPassword){exit 7}
    $pattern=$null
    if($edits[0].Current.IsEnabled -and $edits[0].TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern,[ref]$pattern)){
        if($pattern.Current.Value){exit 20}
        if(!$pattern.Current.IsReadOnly){return $pattern}
    }
}
# Do not assume the tab and editable field mount in the same frame.
# The dialog stays pinned, so closing it never redirects input elsewhere.
$ready=[Diagnostics.Stopwatch]::StartNew()
$requested=$false
$readyToType=$false
while($ready.ElapsedMilliseconds -lt 1800){
    Start-Sleep -Milliseconds 70
    Assert-MiniWindow
    try {
        $tabs=@(Find-MiniType $dialog ([System.Windows.Automation.ControlType]::TabItem) | Where-Object {$_.Current.Name -cin @('对话','Chats')})
        if(!$tabs.Count){continue}
        if($tabs.Count -ne 1){exit 19}
        $edit=Get-MiniInput
        if(!$edit){continue}
        $tab=$tabs[0].GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern)
        if($tab.Current.IsSelected){$readyToType=$true;break}
    } catch [System.Windows.Automation.ElementNotAvailableException] {
        continue
    }
    if(!$requested){
        $requested=$true
        $tab.Select()
        # A slow UIA Select call must not consume the field readiness budget.
        $ready.Restart()
    }
}
if(!$readyToType -or !$tab.Current.IsSelected){exit 19}
Assert-MiniWindow
if($edit.Current.Value){exit 20}
$edit.SetValue($title)
# A result is a title, project and timestamp. Reject snippets, partial hits,
# archived/cloud badges and duplicate matches. Re-check after async rendering.
function Find-MiniMatch {
    if(!$tab.Current.IsSelected -or $edit.Current.Value -cne $title){exit 20}
    foreach($item in (Find-MiniType $dialog $button)){
        $info=$item.Current
        if(!([string]$info.ClassName).StartsWith('flex min-h-[50px] w-full ')){continue}
        # Chromium flattens button text into one accessible name.
        $label=[string]$info.Name
        foreach($project in $projects){
            $prefix=$title+' '+$project+' '
            if(!$label.StartsWith($prefix,[StringComparison]::Ordinal)){continue}
            if($label.Substring($prefix.Length) -cmatch '^((\d{4}-)?\d{2}-\d{2} |\d{2}/\d{2}(/\d{4})? )?([01]\d|2[0-3]):[0-5]\d$'){
                $item
                break
            }
        }
    }
}
# A stable result can arrive quickly or be replaced during the search.
# Require two observations of the same control. Never repeat an invocation.
$watch=[Diagnostics.Stopwatch]::StartNew()
$candidate=$null
while($watch.ElapsedMilliseconds -lt 8000){
    Start-Sleep -Milliseconds 130
    Assert-MiniWindow
    try {
        $matchesFound=@(Find-MiniMatch)
        if($matchesFound.Count -gt 1){exit 21}
        if(!$matchesFound.Count){$candidate=$null;continue}
        if(!$candidate -or ![System.Windows.Automation.Automation]::Compare($candidate,$matchesFound[0])){
            $candidate=$matchesFound[0]
            $since=$watch.ElapsedMilliseconds
            continue
        }
        if($watch.ElapsedMilliseconds-$since -lt 220 -or $watch.ElapsedMilliseconds -lt 600){continue}
        if(!$tab.Current.IsSelected -or $edit.Current.Value -cne $title){exit 20}
    } catch [System.Windows.Automation.ElementNotAvailableException] {
        $candidate=$null
        continue
    }
    Invoke-MiniControl $matchesFound[0]
    Confirm-MiniJump
}
exit 22
