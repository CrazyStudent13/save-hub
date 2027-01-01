# 发布记录维护

SaveHub 的版本记录只有一个来源：`docs/releases/vX.Y.Z.md`。「版本一览」和左侧时间线都从这些文件自动生成，不另设 `CHANGELOG.md`，也不需要在配置或组件里手工加版本。

## 时间线和文档怎么对应

```text
docs/releases/v0.1.0.md
        │  frontmatter: title / date / summary
        ├─ 左侧时间线      docs/.vitepress/releases.ts
        ├─ 版本一览表      docs/releases/releases.data.js + ReleaseOverview.vue
        └─ 版本详情页      /releases/v0.1.0
```

- 新增/删除一个版本文件，重新启动或构建文档站后，时间线、版本一览、详情页同步变化。
- 同一「主.次」系列按 `vX.Y.0`（中版本）和 `vX.Y.Z`（小版本）分组；小版本折叠在所属中版本下面。
- 每个版本对应一个页面，版本一览的版本号和左侧时间线都直接指向该页。

## 版本号怎么升

按本次改动的最高级别取一档（小改 / 大改 / 全新模块），在发布记录里用一句话写清理由：

| 改动性质 | 级别 | 版本变化 |
|---|---|---|
| 修复 bug、重构、性能、样式、文档、测试、工程杂项等小改 | patch | X.Y.Z → X.Y.(Z+1) |
| 较大的功能或能力增强，涉及多个模块，但不构成全新模块 | minor | X.Y.Z → X.(Y+1).0 |
| 全新模块、破坏性改动或架构级重做 | major | X.Y.Z → (X+1).0.0 |

当前 0.x 阶段也按同一规则升，首个全新模块从 0.1.0 升到 1.0.0。

## 新增一个版本

1. 确认改动已经完成并验证；把 `build/config.yml` 的 `info.version` 和 `internal/service/settings.go` 的 `Version` 常量都改成 `X.Y.Z`（设置里的「关于」读取这个常量），再在仓库根目录运行 `wails3 task common:update:build-assets` 同步 `build/windows/info.json`、`build/darwin/Info.plist` 等构建资源的版本号。
2. 新建 `docs/releases/vX.Y.Z.md`，模板：

   ```md
   ---
   title: vX.Y.Z
   date: 'YYYY-MM-DD'
   summary: '一句话说明这个版本的主题'
   ---

   # vX.Y.Z

   **发布日期**：YYYY-MM-DD　**版本**：`vX.Y.Z`

   一两句话概述这个版本。

   ## 新增

   - ...

   ## 怎么验收

   - ...

   ## 已知限制

   - ...
   ```

   文件名、`title` 必须完全一致（`vX.Y.Z`），并填写 `date`、`summary`。缺少或写错时文档构建会报错。
3. 更新 `docs/progress.md`：把已完成的事项移走，留下新的未完成事项；如果使用说明有变化，同步更新 `docs/guide/` 下对应页面。
4. 运行检查（仓库根目录）：

   ```sh
   go test ./internal/...
   go vet . ./internal/...
   $env:GOOS='darwin'; go vet -tags purego . ./internal/...; Remove-Item Env:GOOS
   cd views; npx vue-tsc --noEmit; cd ..
   wails3 build
   npm --prefix docs run build
   ```

5. 在 `dev` 提交发版提交，首行 `release: vX.Y.Z（YYYY-MM-DD）`，详情分条放正文。需要发到主分支时，用 `--no-ff` 把 `dev` 合入 `master`，在合并提交上打 annotated tag `vX.Y.Z`，然后回到 `dev`。推送只在用户明确要求时执行；推送后的问题走下一个 patch，不改写历史。完整操作见 `.agents/skills/release/SKILL.md`。

## 打安装包

前置条件：开发机装有 NSIS（`winget install NSIS.NSIS`；`makensis` 默认不进 PATH，运行时要把 `C:\Program Files (x86)\NSIS` 加进 PATH）。每用户安装、简体中文向导、WebView2 缺失时静默安装、卸载保留 `data` 数据文件夹，这些都由 `build/windows/nsis/project.nsi` 和 `wails_tools.nsh` 负责；版本号来自 `config.yml` 的 `info`（改过就先跑 `wails3 task common:update:build-assets`）。

```sh
$env:Path = "C:\Program Files (x86)\NSIS;$env:Path"
wails3 task windows:package INSTALL_SCOPE=user
```

产物是 `bin\save-hub-amd64-installer.exe`（每用户安装到 `%LOCALAPPDATA%\Programs\SaveHub`，不需要管理员权限）。要整台机器安装（Program Files、需要 UAC），把 `INSTALL_SCOPE` 换成 `machine`。

发布前在真实系统上装一遍、用一遍、卸一遍：安装时不要把目录选到已有存档库的文件夹（程序文件会写进库里）；卸载时检测到 `data` 数据文件夹会询问：保留（弹窗告知位置）还是清空整个目录。安装包未签名，首次运行会有 SmartScreen 警告，消除它需要代码签名证书（`wails3 task windows:sign:installer`，目前没有证书）。

## 本地预览

```sh
cd docs
npm install     # 首次
npm run dev     # http://localhost:5173
npm run build   # 检查死链，输出到 docs/.vitepress/dist
```

部署到子路径时只改 `docs/.vitepress/config.mts` 的 `base`，文档内容和链接不需要重写；目前还没有部署。

## 和 nest-article 文档站的区别

SaveHub 复用了 nest-article 的版本一览表和侧栏时间线交互，但版本数据从 Markdown 的 frontmatter 自动读取，因此新增版本只需新增一个文件，不用再同步组件数组、侧栏配置和详情页三处。
