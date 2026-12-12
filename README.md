<div align="center">

<img src="assets/logo.svg" alt="Sub2API Logo" width="128" />

# Sub2API 二开库

**AI API 网关平台（订阅配额分发）· 二次开发版本**

基于一开库 [`Wei-Shaw/sub2api`](https://github.com/Wei-Shaw/sub2api) `v0.2.29`

[中文](README.md) · [日本語](README_JA.md)

</div>

> **二开库 = 一开库 + 鹈鹕测智 + 账号模型白名单工具。**
> 协议、计费、调度、账号体系、前端骨架全部跟随一开库；本仓库在上游基线上维护二开补丁，不引入其他分支的运营能力。

## 与一开库的区别

| 维度 | 一开库（上游 `Wei-Shaw/sub2api`） | 二开库（本仓库） |
| --- | --- | --- |
| 定位 | 官方通用版本 | 自用二次开发版，保留本仓库特有补丁 |
| 代码基线 | 官方 `main`，当前 `v0.2.29` | 同一基线 + 二开补丁；`backend/cmd/server/VERSION` 使用 `-erkai.N` 后缀 |
| 鹈鹕测智 | 无 | 账号级测智/定时计划、分组测试、用户展示页、公开只读 API、测试成本 |
| 模型白名单 | 仅选择与保存模型清单 | 增加逐模型可用性测试、移除不可用模型、测智、同步上游模型 |
| 用量明细 | 原生 Token/费用/延迟列 | 管理端与用户端明细表、Token 悬浮明细及导出新增「缓存命中率」字段 |
| 上游声明倍率 | 仅探测与展示上游声明计费倍率 | 探测倍率成功后同步探测上游 `/v1/usage`，在倍率列内联与悬浮详情中展示上游站点余额 |
| 导出到 CC-Switch | 按分组平台直接导入默认客户端（仅 Antigravity 弹窗选 Claude/Gemini） | 所有密钥导出前统一弹窗选择 CC-Switch 目标应用（支持全部 17 个深链应用并自动标记推荐项） |
| 在线自更新 | 指向一开库，Docker 内仍允许原地替换二进制 | 更新源改指二开库、支持 `-erkai.N` 版本比较，容器内禁用原地自更新/回退且 `/app/sub2api` 设为只读 |
| 公开接口 | 官方既有接口 | 新增只读 `GET /api/v1/public/pelican-showcase` |
| 数据库迁移 | 官方迁移 | 在官方迁移之后追加 `262`–`265`（鹈鹕测智）、`266`（账号按分组可用模型筛选）、`267`（账号按分组禁用缓存计费） |
| 版本号 | 官方发版号 | 基线跟随上游 `0.2.29`，二开发布使用 `-erkai.N` 后缀（当前 `0.2.29-erkai.1`） |
| 其他功能 | 原生 | 不改、不重复实现；随上游同步 |
| 分支 | 官方多分支 | 仅 `main` |
| 代码增量 | — | `backend/internal/service/pelican_*`、`backend/internal/repository/pelican_*`、`frontend/src/views/**/Pelican*`、`docs/pelican-*` |

一句话：两者在协议、计费、调度和账号行为上应当一致；看到差异时，**先怀疑同步滞后或 bug**，不要当成二开特性。

需要看实际差异时：

```bash
git remote add upstream https://github.com/Wei-Shaw/sub2api.git  # 已存在可跳过
git fetch upstream
git log --oneline --no-merges upstream/main..main   # 二开自己的提交
git diff --stat upstream/main...main                # 内容差异
```

## 功能一：鹈鹕测智

一条「出题 → 调度器选号作答 → 记录/展示」的测试链路，分三层：

### 1. 账号级测智（排查单个账号）

- 入口：账号管理 → 账号「更多」→ **鹈鹕测智**
- 手动出题：模型、题目、思考强度、并行份数（1–8）
- 定时测试：标准 5 段 Cron，可设保留条数、自动恢复
- 结果：保存 HTML/文本、耗时、当时的模型与思考强度；支持下载
- 防重跑：账号级计划租约，进程崩溃后自动过期

### 2. 分组测试（管理员出题，调度器选号）

- 入口：`/admin/pelican-tests`
- 每个测试绑定一个分组，账号由网关调度器按真实请求规则挑选
- 出内容前失败会自动换号（最多 3 个账号）；遵守账号模型映射
- 记录测试消耗（按上游返回的 token 用量与账号成本倍率折算）
- 历史按条数/天数清理

### 3. 用户展示页

- 入口：`/pelican-showcase`
- 只展示「建了分组测试」的分组作品，可设置保留张数与天数
- 公开只读 API：`GET /api/v1/public/pelican-showcase`（本站 API Key 鉴权）

相关迁移：`262_pelican_scheduled_tests`、`263_pelican_showcase_items`、`264_pelican_group_tests`、`265_pelican_group_test_costs`。

## 功能二：账号模型白名单工具

编辑账号 → 模型白名单区域新增四个操作：

| 操作 | 作用 |
| --- | --- |
| 测试可用性 | 逐模型发起真实测试请求，标记可用/不可用 |
| 移除不可用模型 | 一键移除测试失败的模型 |
| 测试智力 | 用糖果题（答案 21）判断模型是否真的会推理 |
| 同步上游模型 | 按平台从上游拉取模型清单并合并 |

边界：可用性以「请求是否成功完成」为准，不校验上游实际返回的模型身份；思考强度元数据取不到时回退默认档位。

## 快速开始

环境：Go 1.27+、Node.js、PostgreSQL 15+、Redis 7+（Docker 部署可忽略前三项）。

```bash
git clone https://github.com/damian2848/sub2api.git
cd sub2api
# 推荐：一键 Docker 部署（自动生成配置与数据卷）
sudo bash deploy/docker-deploy.sh
```

其他部署方式：

- Docker Compose：`deploy/docker-compose.yml`，说明见 [deploy/README.md](deploy/README.md)
- 二进制 + systemd：`deploy/install.sh` 与 `deploy/sub2api.service`
- 源码构建：`make build`（前端产物会写入 `backend/internal/web/dist`）

本库新增迁移会在启动时自动应用。

## 与一开库同步

```bash
git fetch upstream
git checkout main
git merge upstream/main
```

冲突通常集中在：

- `backend/internal/service/account_test_service.go`（测试载荷）
- `backend/internal/repository/scheduled_test_repo.go`（计划/结果 SQL）
- `backend/internal/server/routes/admin.go`、`backend/internal/server/router.go`（路由）
- `backend/internal/handler/handler.go`、`backend/internal/service/wire.go`（依赖注入）
- 前端 `AccountsView.vue`、`ScheduledTestsPanel.vue`、i18n 文案

合并后至少跑一遍：

```bash
cd backend && go build ./... && go test ./...
cd ../frontend && pnpm install --frozen-lockfile && pnpm build
```

## 已知边界

- **数据库不兼容早期三开版本**：早期 `三开` 的迁移历史与一开库不同；本库从一开库迁移序列继续。旧库不能直接换容器启动，需新库或单独做迁移对账（旧状态可参考 tag `archive/sankai-0.2.84`）。
- 模型可用性测试不做上游模型身份校验。
- 测试成本依赖上游返回 usage；未返回时显示「未记录」。
- 二开只维护上述两项功能；其他上游问题请优先对照一开库复现。

## 免责声明

本项目仅供技术学习与研究使用。使用本项目可能违反上游服务条款，由此产生的账号封禁、服务中断、数据丢失等风险由使用者自行承担。请遵守所在国家或地区的法律法规，勿用于任何违法用途。

## 许可证

沿用一开库的许可证，见 [LICENSE](LICENSE)。
