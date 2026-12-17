# Bid Monitor · 智能标讯监测

面向商务团队的公开招标信息工作流。按时间窗口发现公告，逐份读取正文和附件，将采购范围归属到具体标段，再按订阅条件筛选、导出和投递。每条命中都应能回查原文。

## 文档

- [系统架构与异常处理](docs/architecture.md)
- [国家电投 ESPIC 试点与验收方法](docs/espic.md)

## 技术路线

前端选用 React 19、TypeScript、Vite 与 Ant Design。后端选用 Go、Gin、LangChainGo 和 PostgreSQL，动态页面由 Chromium 处理。通过 Docker Compose 部署，使用 Excelize 生成报表。

本次发布为设计版本。设计文档描述目标能力，不代表已经完成线上采集验收。部署时请遵守各平台的访问规则，密钥、原始附件、业务结果和浏览器会话仅保留在受控环境。
