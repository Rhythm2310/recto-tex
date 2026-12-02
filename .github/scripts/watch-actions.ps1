param(
    [string]$Repo = "Rhythm2310/recto-tex",
    [string]$Sha = "",
    [int]$PollSeconds = 5,
    [int]$TimeoutSeconds = 900
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($Sha)) {
    $Sha = (git rev-parse HEAD).Trim()
}

$headers = @{
    "User-Agent" = "recto-actions-watcher"
    "Accept"     = "application/vnd.github+json"
}

$token = $env:GITHUB_TOKEN
if ([string]::IsNullOrWhiteSpace($token)) {
    $token = $env:GH_TOKEN
}
if (-not [string]::IsNullOrWhiteSpace($token)) {
    $headers["Authorization"] = "Bearer $token"
}

Write-Host "Watching GitHub Actions for $Repo @ $Sha ..."
$deadline = (Get-Date).AddSeconds($TimeoutSeconds)
$run = $null

while ((Get-Date) -lt $deadline) {
    $runsResp = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/actions/runs?head_sha=$Sha&per_page=10" -Headers $headers
    if ($runsResp.workflow_runs -and $runsResp.workflow_runs.Count -gt 0) {
        $run = $runsResp.workflow_runs[0]
        break
    }
    Start-Sleep -Seconds $PollSeconds
}

if ($null -eq $run) {
    Write-Error "Timed out waiting for GitHub Actions run for commit $Sha."
    exit 2
}

Write-Host "Run #$($run.run_number) ($($run.name)): $($run.html_url)"
$seenJobStates = @{}
$reportedFailureLogs = @{}

function Show-JobFailureDetails {
    param($Job)
    Write-Host ""
    Write-Host "=== FAILURE DETAILS: $($Job.name) (id=$($Job.id)) ===" -ForegroundColor Red
    Write-Host "URL: $($Job.html_url)"

    foreach ($step in $Job.steps) {
        if ($step.conclusion -eq "failure") {
            Write-Host "  Failed step #$($step.number): $($step.name)" -ForegroundColor Red
        }
    }

    try {
        $annResp = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/check-runs/$($Job.id)/annotations" -Headers $headers
        foreach ($a in $annResp) {
            Write-Host "  [$($a.annotation_level)] $($a.path):$($a.start_line): $($a.message)" -ForegroundColor Yellow
        }
    } catch {
        # Ignore annotation lookup errors
    }

    if (-not [string]::IsNullOrWhiteSpace($token)) {
        try {
            $logText = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/actions/jobs/$($Job.id)/logs" -Headers $headers
            $lines = $logText -split "`r?`n"
            $tail = $lines | Select-Object -Last 120
            Write-Host "--- Last 120 log lines ---"
            $tail | ForEach-Object { Write-Host $_ }
        } catch {
            Write-Host "  (Could not fetch raw job logs via API: $($_.Exception.Message))"
        }
    } else {
        Write-Host "  (Set GITHUB_TOKEN or GH_TOKEN to stream raw job logs directly via API.)"
    }
}

while ((Get-Date) -lt $deadline) {
    $run = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/actions/runs/$($run.id)" -Headers $headers
    $jobsResp = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/actions/runs/$($run.id)/jobs?per_page=100" -Headers $headers

    foreach ($job in $jobsResp.jobs) {
        $stateKey = "$($job.status):$($job.conclusion)"
        if ($seenJobStates[$job.id] -ne $stateKey) {
            $seenJobStates[$job.id] = $stateKey
            $summary = if ($job.conclusion) { "$($job.status) [$($job.conclusion)]" } else { "$($job.status)" }
            Write-Host ("[{0}] {1}: {2}" -f (Get-Date -Format "HH:mm:ss"), $job.name, $summary)
        }
        if ($job.status -eq "completed" -and $job.conclusion -ne "success" -and $job.conclusion -ne "skipped" -and -not $reportedFailureLogs.ContainsKey($job.id)) {
            $reportedFailureLogs[$job.id] = $true
            Show-JobFailureDetails -Job $job
        }
    }

    if ($run.status -eq "completed") {
        Write-Host ""
        Write-Host "Workflow completed with conclusion: $($run.conclusion) ($($run.html_url))"
        if ($run.conclusion -eq "success") {
            exit 0
        }
        exit 1
    }

    Start-Sleep -Seconds $PollSeconds
}

Write-Error "Timed out waiting for run #$($run.run_number) to finish."
exit 2
