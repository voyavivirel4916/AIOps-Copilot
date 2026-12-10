param(
 [Parameter(Mandatory)][string]$BaseUrl,
 [Parameter(Mandatory)][string]$Label,
 [int]$Requests=100,
 [int]$Concurrency=16
)
$ErrorActionPreference='Stop'
$client=[System.Net.Http.HttpClient]::new()
$client.Timeout=[TimeSpan]::FromSeconds(10)
$prefix=[guid]::NewGuid().ToString('N')
$clock=[Diagnostics.Stopwatch]::StartNew()
$rows=[Collections.Generic.List[object]]::new()
try {
 for($i=0;$i -lt $Requests;$i+=$Concurrency){
  $batch=@(for($j=$i;$j -lt [Math]::Min($i+$Concurrency,$Requests);$j++){
   $id="bench-$prefix-$j"
   $json=@{id=$id;incident_id='inc-002';log_text=('x'*1024)} | ConvertTo-Json -Compress
   $content=[System.Net.Http.StringContent]::new($json,[Text.Encoding]::UTF8,'application/json')
   $row=[ordered]@{id=$id; started_ms=$clock.Elapsed.TotalMilliseconds; http=0; accepted_ms=$null; terminal=$null; terminal_ms=$null}
   $task=$client.PostAsync("$BaseUrl/diagnoses",$content)
   [pscustomobject]@{row=$row; task=$task; content=$content}
  })
  while($batch.Count){
   $batch=@(foreach($item in $batch){
    if(!$item.task.IsCompleted){$item;continue}
    $response=$item.task.GetAwaiter().GetResult()
    $item.row.http=[int]$response.StatusCode
    $item.row.accepted_ms=$clock.Elapsed.TotalMilliseconds
    $rows.Add([pscustomobject]$item.row)
    $response.Dispose()
    $item.content.Dispose()
   })
   if($batch.Count){Start-Sleep -Milliseconds 1}
  }
 }
 $submitMs=$clock.Elapsed.TotalMilliseconds
 $deadline=$submitMs+30000
 do {
  $pending=@($rows | Where-Object {$_.http -eq 202 -and !$_.terminal})
  foreach($row in $pending){
   $json=$client.GetStringAsync("$BaseUrl/diagnoses/$($row.id)").GetAwaiter().GetResult() | ConvertFrom-Json
   if($json.status -in 'completed','failed'){
    $row.terminal=$json.status
    $row.terminal_ms=$clock.Elapsed.TotalMilliseconds
   }
  }
  if($pending.Count){Start-Sleep -Milliseconds 5}
 }while($pending.Count -and $clock.Elapsed.TotalMilliseconds -lt $deadline)
 [pscustomobject]@{label=$Label;requests=$Requests;concurrency=$Concurrency;submit_ms=$submitMs;elapsed_ms=$clock.Elapsed.TotalMilliseconds;rows=$rows} | ConvertTo-Json -Depth 5
}finally{$client.Dispose()}
