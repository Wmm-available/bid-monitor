# Bid Monitor · 智能标讯监测

面向商务团队的公开招标信息工作流。按时间窗口发现公告，逐份读取正文和附件，将采购范围归属到具体标段，再按订阅条件筛选、导出和投递。每条命中都应能回查原文。

## 文档

- [系统架构与异常处理](docs/architecture.md)
- [国家电投 ESPIC 试点与验收方法](docs/espic.md)
- [本地部署、测试与运行限制](docs/运行说明.md)

## 技术路线

前端选用 React 19、TypeScript、Vite 与 Ant Design。后端选用 Go、Gin、LangChainGo 和 PostgreSQL，动态页面由 Chromium 处理。通过 Docker Compose 部署，使用 Excelize 生成报表。

当前代码为单机试点版本。默认关闭 ESPIC 在线采集，使用合成公告即可运行完整演示。原站全量验收和真实模型联调需单独完成。密钥、原始附件、业务结果和浏览器会话仅保留在受控环境。

## 快速启动

安装 Docker Compose 并启动 Docker 引擎。在项目根目录用 PowerShell 7 运行以下命令。已有配置时保留原值。

```powershell
if (-not (Test-Path -LiteralPath '.env')) {
    $password = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(24))
    (Get-Content -LiteralPath '.env.example') -replace '^POSTGRES_PASSWORD=$', "POSTGRES_PASSWORD=$password" |
        Set-Content -LiteralPath '.env' -Encoding utf8
}
docker compose build api
docker compose up -d --wait
```

打开[标讯工作台](http://127.0.0.1:18080/)，点击“运行演示”，完成后进入“标讯结果”。也可在项目根目录运行 `./scripts/verify.ps1` 自动创建一批演示数据并验证报表和模拟投递。
