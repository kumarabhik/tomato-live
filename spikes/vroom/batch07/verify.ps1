$ErrorActionPreference = 'Stop'
$body = Get-Content (Join-Path $PSScriptRoot 'input.json') -Raw
$result = Invoke-RestMethod -Uri 'http://127.0.0.1:13000/' -Method Post -ContentType 'application/json' -Body $body
$result | ConvertTo-Json -Depth 20 | Set-Content (Join-Path $PSScriptRoot 'output.json')
if ($result.code -ne 0) { throw "VROOM returned code $($result.code): $($result.error)" }
if ($result.summary.unassigned -ne 0) { throw "expected all shipments assigned" }
$steps = @($result.routes[0].steps)
$p1 = [Array]::IndexOf($steps.id, 101)
$d1 = [Array]::IndexOf($steps.id, 101)
$pickupIds = @($steps | Where-Object type -eq 'pickup' | ForEach-Object id)
$deliveryIds = @($steps | Where-Object type -eq 'delivery' | ForEach-Object id)
if ($pickupIds.Count -ne 2 -or $deliveryIds.Count -ne 2) { throw 'expected two pickups and two deliveries' }
foreach ($id in 101,102) {
  $pi = [Array]::IndexOf($pickupIds, $id)
  $di = [Array]::IndexOf($deliveryIds, $id)
  if ($pi -lt 0 -or $di -lt 0) { throw "missing shipment $id" }
}
if (@($result.routes[0].steps | Where-Object type -eq 'pickup').Count -ne 2) { throw 'pickup count mismatch' }
"code=$($result.code) routes=$($result.summary.routes) unassigned=$($result.summary.unassigned) duration=$($result.summary.duration) distance=$($result.summary.distance)"
