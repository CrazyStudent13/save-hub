---
name: release
description: save-hub 发版流程——按改动级别决定版本号（修复小改升 patch、较大改动升 minor、全新模块或破坏性改动升 major），同步版本号与构建资源、写发布记录、更新进度和说明、跑完检查后提交 release，并按约定合并主分支、打 annotated tag。Use whenever the user says 发布 / 发版 / 发布一下 / 出个版本 / 推版本号 / 打标签 / 打 tag / release；单纯说“提交”或“合并到主分支”不触发本 skill。
---

# save-hub 发版流程

目标：每次发布都稳定走完「定版本 → 改文件 → 跑检查 → 提交 → 合并打标签」，并把版本级别和验证结果汇报清楚。流程参考 nest-article 的 release skill，按 SaveHub 桌面端和文档站的实际情况调整。

## 0. 前置核查（不满足先停下确认）

1. `git status --short` 干净；当前在 `dev`。用 `git log --oneline master..dev` 核对本次要发布的提交范围。
2. 看 `git tag -l 'v*'` 和 `docs/releases/` 确认上一个版本，梳理本次改动内容。
3. 有未提交改动、分支状态不明，或改动里混着未完成功能时，先停下问用户，不要顺手夹带发布。

## 1. 决定版本号

按本次改动的最高级别取一档（major > minor > patch）：

| 改动性质 | 级别 | 版本变化 |
|---|---|---|
| 修复 bug、重构、性能、样式、文档、测试、工程杂项等小改 | patch | X.Y.Z → X.Y.(Z+1) |
| 较大的功能或能力增强，涉及多个模块，但不构成全新模块 | minor | X.Y.Z → X.(Y+1).0 |
| 全新模块、破坏性改动或架构级重做 | major | X.Y.Z → (X+1).0.0 |

- 当前 0.x 阶段也按同一规则升：首个全新模块从 0.1.0 升到 1.0.0，不另设 0.x 特例。
- 判断看“是否新增了独立模块 / 是否改变用户需要重新适应的约定”；拿不准时优先按较低一级保守处理，确实分不清再向用户说明两个候选级别和理由。
- 在发布记录里用一句话写清定级理由。

## 2. 改版本号和构建资源

1. 修改 `build/config.yml` 的 `info.version` 和 `internal/service/settings.go` 的 `Version` 常量为 `X.Y.Z`（设置里的「关于」读取这个常量）。
2. 在仓库根目录运行 `wails3 task common:update:build-assets`，让 `build/windows/info.json`、`build/darwin/Info.plist` 等构建资源同步版本号；只接受生成产生的受控文件差异，不手改这些生成文件，也不带入未跟踪的新平台目录。
3. 新建 `docs/releases/vX.Y.Z.md`，模板和必填项见 `docs/development/releasing.md`：文件名与 `title` 完全一致，填写 `date`（`YYYY-MM-DD`）和一句话 `summary`；正文按实际改动写（新增 / 修复 / 改进、怎么验收、已知限制），没做的不要写成已完成。
4. 更新 `docs/progress.md`：把已完成事项移走，留下新的未完成项；用户可见行为有变化时同步更新 `docs/guide/` 对应页面。

## 3. 发布检查（合并和打标签之前）

按改动范围运行，任何一项失败都先修复再继续，不带失败状态去合并或打标签：

- Go 改动：`go test ./internal/...`、`go vet . ./internal/...`；Mac 方向检查用 PowerShell `$env:GOOS='darwin'; go vet -tags purego . ./internal/...; Remove-Item Env:GOOS`，Git Bash 可用 `GOOS=darwin go vet -tags purego . ./internal/...`。
- 前端改动：`cd views && npx vue-tsc --noEmit`。
- 应用构建：`wails3 build`；确认 `bin/` 只保留 `save-hub.exe` 和 `data/`，不留副本。
- 文档改动（每次发版都跑）：`npm --prefix docs run build`（首次需先在 `docs/` 执行 `npm install`），检查死链和版本页 frontmatter。

## 4. 提交发布

在 `dev` 上提交发版提交，消息格式（无 scope，遵循 commit skill）：

```text
release: vX.Y.Z（YYYY-MM-DD）

- 版本号对齐：<旧版本> → vX.Y.Z（<patch/minor/major>：<一句话理由>）
- 同步构建资源版本号
- 新增 docs/releases/vX.Y.Z.md 发布记录
- 更新 docs/progress.md 和对应使用说明
```

首行只保留 `release: vX.Y.Z（YYYY-MM-DD）`（全角括号，不加说明和破折号），详情分条放正文。提交前按 commit skill 检查敏感信息和应忽略文件。

## 5. 合并主分支和打标签

用户明确要求发版并把改动放到主分支时：

```sh
git checkout master
# 确认 master 状态正常，不覆盖未知改动
git merge dev --no-ff -m "merge: dev → master 发布 vX.Y.Z" -m "- 版本号与构建资源对齐到 vX.Y.Z
- 收录 docs/releases/vX.Y.Z.md 发布记录
- 同步进度与使用说明"
git tag -a vX.Y.Z -m "vX.Y.Z：<一句话版本概述>"
git checkout dev
```

- annotated tag 打在 `master` 的合并提交上，让合并提交和版本标签一一对应。
- 默认只完成本地提交、合并和打标签；只有用户明确说推送时，才执行 `git push origin master dev vX.Y.Z`。
- 推送后的问题不改写已推送的 tag 或 `master`，追加下一个 patch 修复。
- 用户只说「合并到主分支」而没有要求发版时，只做合并，不编造版本号、不写发布记录、不打标签。

## 6. 汇报

发版结束报告：

- 版本级别和理由、旧版本 → 新版本号
- 发布记录、进度和使用说明的改动
- 实际跑过的检查及结果（没跑就说明没跑）
- release / merge 提交和 tag 的哈希，标签指向，以及是否推送（默认未推送）
- 遗留事项和已知限制
