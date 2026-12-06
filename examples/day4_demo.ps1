param(
    [string]$BaseUrl = 'http://localhost:8081',
    [switch]$Insufficient
)

$ErrorActionPreference = 'Stop'
$tag = [Guid]::NewGuid().ToString('N').Substring(0, 12)
$incidentID = "inc-$tag"
$diagnosisID = "diag-$tag"
$logText = '10:02:01 ERROR service=order-api connect mysql 10.0.0.8:3306: i/o timeout'
if ($Insufficient) {
    $logText = '10:02:01 INFO service=order-api request started'
}

$incidentBody = @{
    id = $incidentID
    service_id = 'svc-001'
    title = 'Day 4 log analysis'
} | ConvertTo-Json
$null = Invoke-RestMethod "$BaseUrl/incidents" -Method Post `
    -ContentType 'application/json; charset=utf-8' `
    -Body ([Text.Encoding]::UTF8.GetBytes($incidentBody)) -TimeoutSec 10

$diagnosisBody = @{
    id = $diagnosisID
    incident_id = $incidentID
    log_text = $logText
} | ConvertTo-Json
$submitted = Invoke-RestMethod "$BaseUrl/diagnoses" -Method Post `
    -ContentType 'application/json; charset=utf-8' `
    -Body ([Text.Encoding]::UTF8.GetBytes($diagnosisBody)) -TimeoutSec 10
Write-Output ("Accepted diagnosis {0}, initial status {1}" -f $submitted.id, $submitted.status)

$deadline = [DateTime]::UtcNow.AddSeconds(65)
do {
    $diagnosis = Invoke-RestMethod "$BaseUrl/diagnoses/$diagnosisID" -TimeoutSec 10
    if ($diagnosis.status -eq 'completed') {
        if ($null -eq $diagnosis.report) {
            throw "Completed diagnosis $diagnosisID has no model report. Check DIAGNOSIS_PROVIDER."
        }
        $diagnosis | Select-Object id, incident_id, status, report | ConvertTo-Json -Depth 8
        return
    }
    if ($diagnosis.status -eq 'failed') {
        throw "Diagnosis $diagnosisID failed. Check the server log for this ID."
    }
    Start-Sleep -Milliseconds 500
} while ([DateTime]::UtcNow -lt $deadline)

throw "Timed out waiting for $diagnosisID; last status was $($diagnosis.status)."
