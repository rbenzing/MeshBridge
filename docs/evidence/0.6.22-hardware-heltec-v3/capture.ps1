param([string]$Port, [int]$Seconds, [string]$Out)
$sp = New-Object System.IO.Ports.SerialPort $Port, 115200, 'None', 8, 'One'
$sp.DtrEnable = $false; $sp.RtsEnable = $false; $sp.ReadTimeout = 500
$sp.Open()
$w = [System.IO.StreamWriter]::new($Out)
$end = (Get-Date).AddSeconds($Seconds)
while ((Get-Date) -lt $end) { try { $w.Write($sp.ReadExisting()); $w.Flush() } catch {} ; Start-Sleep -Milliseconds 100 }
$sp.Close(); $w.Close()
