#requires -Version 7.0
# 使用现有本地部署验证完整链路。仅创建演示批次，不连接原站、模型或 SMTP 服务器。
param([int]$Port = 18080)
$ErrorActionPreference = 'Stop'
$root = "http://127.0.0.1:$Port"
$api = "$root/api/v1"
function Invoke-BidDemoPost([string]$Path, [hashtable]$Payload) {
    Invoke-RestMethod -Method Post -Uri "$api/$Path" -ContentType 'application/json' -Body ($Payload | ConvertTo-Json -Compress) -TimeoutSec 30
}

$health = Invoke-RestMethod -Uri "$root/healthz"
if ($health.status -ne 'ok') { throw '后端或 PostgreSQL 未就绪' }
$settings = Invoke-RestMethod -Uri "$api/settings"
if ($settings.keyword -ne '储能') { throw '此验收样本要求关键词为“储能”，已停止，没有更改你的订阅。' }
$task = Invoke-BidDemoPost -Path 'runs' -Payload @{mode='demo'}
$path = "runs/$($task.id)"
$deadline = [DateTime]::UtcNow.AddSeconds(45)
do {
    Start-Sleep -Milliseconds 400
    $run = Invoke-RestMethod -Uri "$api/$path"
} while ($run.status -in @('queued','running') -and [DateTime]::UtcNow -lt $deadline)
if ($run.status -ne 'completed' -or $run.notices -ne 2 -or $run.details -ne 2 -or $run.lots -ne 4 -or $run.hits -ne 2 -or $run.reviews -ne 1 -or $run.gaps -ne 0) {
    throw "演示批次异常，任务 $($task.id) $($run.message)"
}
$lots = Invoke-RestMethod -Uri "$api/$path/lots"
if (($lots | Where-Object title -EQ '站区绿化').status -ne 'miss') { throw '资格条件误报' }
if (($lots | Where-Object title -EQ '电网调峰系统建设').status -ne 'hit') { throw '招标范围漏报' }
$logs = Invoke-RestMethod -Uri "$api/$path/logs"
if ($logs.Count -lt 6) { throw '缺少分页或详情日志' }
$response = Invoke-WebRequest -Uri "$api/$path/report.xlsx"
$archive = [IO.Compression.ZipArchive]::new([IO.MemoryStream]::new([byte[]]$response.Content))
try {
    $reader = [IO.StreamReader]::new($archive.GetEntry('xl/worksheets/sheet1.xml').Open())
    [xml]$sheet = $reader.ReadToEnd()
    $reader.Dispose()
    if ($sheet.worksheet.sheetData.row.Count -ne 3) { throw '报表命中行数与任务不一致' }
} finally { $archive.Dispose() }
$sent = Invoke-BidDemoPost -Path "$path/mail-test" -Payload @{}
$again = Invoke-BidDemoPost -Path "$path/mail-test" -Payload @{}
if ($sent.message -notmatch '已接收' -or $again.message -notmatch '无需重复') { throw '模拟投递或去重失败' }
$run | Select-Object id,mode,status,notices,details,lots,hits,reviews,gaps
Write-Output '模拟 SMTP、附件、投递幂等性及合成样本验收通过。'
