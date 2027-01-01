<div align="center">

# <img src="docs/static/logo.svg" width="45" align="center"> Save Any Bot

**简体中文** | [English](./README_en.md)

> **把 Telegram 上的文件转存到多种存储端 📂，支持受限内容与 Telegram 之外的来源**

[![Release Date](https://img.shields.io/github/release-date/krau/saveany-bot?label=release)](https://github.com/krau/saveany-bot/releases)
[![tag](https://img.shields.io/github/v/tag/krau/saveany-bot.svg)](https://github.com/krau/saveany-bot/releases)
[![Build Status](https://img.shields.io/github/actions/workflow/status/krau/saveany-bot/build-release.yml)](https://github.com/krau/saveany-bot/actions/workflows/build-release.yml)
[![Stars](https://img.shields.io/github/stars/krau/saveany-bot?style=flat)](https://github.com/krau/saveany-bot/stargazers)
[![Downloads](https://img.shields.io/github/downloads/krau/saveany-bot/total)](https://github.com/krau/saveany-bot/releases)
[![Issues](https://img.shields.io/github/issues/krau/saveany-bot)](https://github.com/krau/saveany-bot/issues)
[![Pull Requests](https://img.shields.io/github/issues-pr/krau/saveany-bot?label=pr)](https://github.com/krau/saveany-bot/pulls)
[![License](https://img.shields.io/github/license/krau/saveany-bot)](./LICENSE)

</div>

## 特性

- 支持文档、视频、图片、贴纸及 [Telegraph](https://telegra.ph/) 图集
- 支持转存受限频道中禁止转发与保存的内容
- 批量下载
- 流式传输
- 多用户支持
- 基于规则自动分类整理
- 监听指定聊天并按过滤器自动转存
- 从 Web 控制台上传本地文件到任意已配置存储
- 存储端之间互相传输文件
- 集成 yt-dlp，下载视频并转存
- 集成 Aria2，支持直链与磁力链接转存
- 支持编写 JavaScript 解析器插件扩展站点
- 存储端支持：
  - Alist
  - S3
  - WebDAV
  - 本地磁盘
  - Rclone
  - Telegram（重传回指定聊天）

## 个人 fork 说明

本仓库是 [krau/SaveAny-Bot](https://github.com/krau/SaveAny-Bot) 的个人 fork（`zhoujiuci/SaveAny-Bot`），

- **分支**：`feat/batch-ops` 为自改功能分支，`main` 保持上游基线；上游更新以普通 `merge upstream/main` 合入，不使用 rebase 或强推。
- **镜像**：推送 `feat/batch-ops` 或 `custom-v*` 标签时由 GitHub Actions 自动构建并推送 `ghcr.io/zhoujiuci/saveany-bot:latest`（以及 `sha-<短哈希>` 标签）；国内直连 `ghcr.io` 困难时可改用镜像源 `ghcr.nju.edu.cn/zhoujiuci/saveany-bot:latest`。
- **版本号**：由仓库根目录 [`VERSION`](./VERSION) 文件决定（构建脚本校验其为合法 semver，非法或为空则中止构建），`/health`、`/api/v1/meta` 与网页「系统信息」显示该版本号；每次发版只改 `VERSION` 一处。

### 自改功能

- **任务暂停与恢复**：支持全局暂停/恢复与单任务暂停/恢复，新增 `paused` 状态，重启后保持暂停；更新容器前先调用全局暂停，健康检查通过后再恢复。
- **任务回收站**：删除任务改为软删除并进入独立回收站页面，支持按原状态筛选、恢复、彻底删除与清空。
- **批量重试改进**：批量重试改为后台异步任务并返回进度；重试成功、已存在进行中的重试或队列中已有相同任务时，原失败任务统一移入回收站而非物理删除。
- **任务失败原因分类**：失败/部分完成任务分为无文件记录（不可重试）、目标路径已存在、执行被中断、其他错误四类，支持按原因筛选并在任务行展示；无文件记录的任务禁用单任务重试。
- **统一分页**：任务列表与回收站使用同一分页条，支持每页 20 / 50 / 100 / 200 / 500 条及自定义条数（1–1000），自动刷新时保持当前页。
- **界面视觉**：Web 控制台按 Apple HIG / SwiftUI 风格重新设计（系统语义色、毛玻璃侧边栏与弹层、iOS 风格开关、弹窗、通知横幅与加载态），适配浅色/深色、增强对比度与降低透明度。

管理接口使用设置中的 Web Access Token 或启动日志里的 `?token=` 作为 `Authorization: Bearer <token>`。与上游一致的默认启动方式、存储配置与用法见下文及[官方文档](https://sabot.unv.app/)。

## 快速开始

SaveAny-Bot 通过 Web 控制台配置。启动时挂载数据、下载和缓存目录：

```bash
docker run -d --name saveany-bot \
    -p 28080:28080 \
    -e SAVEANY_LISTEN=0.0.0.0:28080 \
    -v ./data:/app/data \
    -v ./downloads:/app/downloads \
    -v ./cache:/app/cache \
    ghcr.io/zhoujiuci/saveany-bot:latest
```

Web 界面默认监听 `127.0.0.1:28080`。启动日志会输出带访问 Token 的直达地址：

```bash
docker logs saveany-bot | grep -E "Web UI available at|Generated web admin password"
```

通过 Docker 端口映射访问时，日志中的 `127.0.0.1` 指宿主机；如果 Docker 运行在另一台机器上，请将 `127.0.0.1` 替换为那台机器的 IP。

`latest` 指向最新构建；需要可复现部署时，请改用具体的版本 tag 或 `sha-<短哈希>`。

直接运行二进制文件时，可通过命令行指定监听地址：

```bash
./saveany-bot --listen 0.0.0.0:28080
```

访问该地址即可登录。首次启动日志同时包含初始管理员密码，登录后可在侧栏修改。若未在「设置 → Web」中指定 Token，每次启动均会重新生成。初次登录可根据指南页面完成配置：

1. 连接 Telegram Bot。
2. 添加存储位置。
3. 授权 Telegram 账号。

完成后向 Bot 发送文件或消息链接，即可在任务页查看转存进度。

若使用预编译二进制文件，解压后直接运行，程序将自动创建 `data/` 目录并输出访问地址：

```bash
./saveany-bot
```

更多存储配置与使用方法请参阅[官方文档](https://sabot.unv.app/)。

## 赞助

如果这个项目对你有帮助，你可以考虑通过以下方式赞助原作者：

- [爱发电](https://afdian.com/a/unvapp)
- TRON: `TDyuEkV6qChgFbMRtveLiLcGWrF5hEYLap`
- EVM: `0xAB77832Ed3E17A5967A8bA3618A7c9bD022f548c`

## 鸣谢

- [gotd](https://github.com/gotd/td)
- [TG-FileStreamBot](https://github.com/EverythingSuckz/TG-FileStreamBot)
- [gotgproto](https://github.com/celestix/gotgproto)
- [tdl](https://github.com/iyear/tdl)
- 所有依赖、贡献者、赞助者与用户。

## 社区和关于作者

- [![通知群组](https://img.shields.io/badge/ProjectSaveAny-Group-blue)](https://t.me/ProjectSaveAny)
- [![讨论区](https://img.shields.io/badge/Github-Discussion-white)](https://github.com/krau/saveany-bot/discussions)
- [![个人频道](https://img.shields.io/badge/Krau-PersonalChannel-cyan)](https://t.me/acherkrau)
