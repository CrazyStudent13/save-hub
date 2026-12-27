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

## 新增一个版本

1. 确认改动已经完成并验证；把 `build/config.yml` 的版本号改成 `X.Y.Z`（设置里的「关于」会显示这个版本）。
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

5. 提交。打 tag、合并到主分支和推送按用户当次要求执行；用户确认发布时，`vX.Y.Z` 的标签打在这个版本的提交上。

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
