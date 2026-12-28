---
name: commit
description: >-
  save-hub 提交信息规范与提交前检查。首行 `<type>(<scope>): <主题>` 为干净短句（禁止破折号），空一行后正文用 `- ` 一条一条分条；
  含 type/scope 白名单、长度与措辞约束、暂存与提交边界，以及每次提交前的敏感信息和应忽略文件检查。
  Use whenever the user says 提交 / 提交一下 / 提交代码 / commit / git commit / 帮我提交 / 提交这些改动。
---

# save-hub 提交规范

目标：首行一眼看清「什么类型、哪一侧、做了什么」；说明分条放正文。规范沿用 nest-article，scope 换成本仓库的三个。`.githooks/commit-msg` 会调用 `scripts/check-commit-msg.mjs` 自动校验。

## 格式（强制）

```
<type>(<scope>): <主题>

- 说明一
- 说明二
```

示例：

```
feat(app): 恢复存档前自动保留当前本地存档

- 恢复流程在换入之前先把本地存档存进留底。
- 留底失败时中止恢复，本地存档保持原样。
```

- 首行小写 type / scope，半角冒号 + 一个空格；**≤72 字符**（含前缀），无句末标点、无 emoji、无破折号 `—` / `——`（U+2014 / U+2015，合并提交同样）。
- **type**：`feat` 新功能 / `fix` 修复 / `refactor` 重构（行为不变）/ `perf` 性能 / `style` 纯样式 / `docs` 文档 / `test` 测试 / `chore` 工程杂项 / `revert` 回滚；不要自造。
- **scope 必填**，只能是：`app` `views` `repo`。
  - `app`：Go 侧，即 `main.go` 和 `internal/`。
  - `views`：视图层，即 `views/` 下的前端代码和配置（`src/`、`index.html`、`vite.config.ts`、`package.json` 等）。不再使用旧写法 `frontend`。
  - `repo`：仓库级的东西，比如 `.gitignore`、`.agents/`、`AGENTS.md`、`README.md`、`docs/`、`scripts/`、`build/` 下的构建配置。
  - 两侧都动了，选主要的那一侧；分不出主次就用 `repo`。禁止复合或自造 scope。
- 主题用中文动宾结构，说清对象 / 结果；禁止「优化」「更新」「修复问题」「update」等空话；一个提交只讲一个主改动，不用 `+` / `/` 串事项，不贴文件列表。
- 正文与首行**空一行**；说明用 `- `（或 `1. `）逐条一行、每条只说一件事，续行缩进两个空格，**不要挤成一大段**。纯机械小改动可省正文；涉及恢复、覆盖本地存档、存储格式变化、破坏性改动的必须写。
- 禁止 `Co-Authored-By:`、`Generated with ...`、`Signed-off-by:`、🤖 等 AI 或工具署名。

## 每次提交前必查（暂存后、commit 前，不用用户再提醒）

- **敏感信息**：逐条看 `git diff --cached`（含新增文件），确认本次提交里没有真实存档库、API Key、账号标识、真实 SteamID、密码或令牌、私钥、本机个人路径、临时脚本、预览数据等。示例一律用假数据；拿不准就不提交，先向用户确认。发现后先把相关内容移出暂存区并处理干净。
- **不该入库的文件**：看 `git status --short` 和 `git diff --cached --name-only`，确认没有把应忽略的文件带进提交。重点留意依赖目录（如 `node_modules/`）、构建产物（如 `views/dist/`、`bin/`、`.wails/`、`.task/`）、缓存、日志、IDE 和工具目录、真实存档库。新装依赖时只提交有意改动的 `package.json` 或锁文件，不提交依赖目录；发现新的应忽略类型时补 `.gitignore` 并移出暂存。必要时用 `git ls-files --others --exclude-standard` 检查未忽略的新文件是否确实该入库。

## 提交流程

1. `git status --short` 核对，只 `git add` 本次相关的路径；不要 `git add -A` / `git add .`。暂存后、commit 前逐项做「每次提交前必查」。
2. 不入库的东西都已经在 `.gitignore` 里（`bin/`、`views/dist/`、`views/node_modules/`、`.task/`、`.zcode/` 等）。`views/bindings/` 是 Go 侧生成的绑定，**必须入库**，跟着产生它的 Go 改动放进同一个提交。
3. 独立目的拆成多个提交；尽量让每个提交都能单独构建。
4. 提交前跑过相关检查，并在汇报里如实说明（没跑就说没跑）：Go 侧 `go vet . ./internal/...` 和 `go test ./internal/...`，前端 `npx vue-tsc --noEmit`，两侧都动了就 `wails3 build`。
5. 用 `git commit -F <message-file>` 提交，文件按上面的格式写；不要 `git commit -am`。
6. 提交信息由 `.githooks/commit-msg` 自动校验：失败了就按提示改 message 再提交，不要用 `--no-verify` 绕过。新克隆里钩子还没启用时，在仓库根目录执行 `git config core.hooksPath .githooks`（在 `views/` 里 `npm install` 的 `prepare` 脚本会自动设置，所以第一次构建之后就会生效）。
7. 用户只说「提交」就不 push、不打 tag、不改已有历史；推送、发版要用户另行发话。

## 特例

- **合并**：手写的合并提交首行用 `merge: <source> → <target>`，≤72 字符、禁破折号，详细说明分条放正文。git 默认生成的 `Merge branch ...` 放行。
- git 默认的 `Revert "..."` / `Reapply "..."` 放行。
- **发版**：格式与流程见 [release skill](../release/SKILL.md)，首行 `release: vX.Y.Z（YYYY-MM-DD）`，不加 scope，说明分条放正文。
