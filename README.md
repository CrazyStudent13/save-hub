<img src="build/appicon.png" align="right" width="128" alt="SaveHub 图标">

# SaveHub

游戏存档管理桌面应用，Windows 本地版。它扫描本机的游戏和存档目录，把存档备份到应用自己的存储里，需要的时候再恢复回本地。当前是本地单机版，不登录，核心功能离线可用；版本历史见[发布记录](docs/releases/index.md)。

> 还在开发中，目前没有安装包；Mac 版以后再做。

和站点项目 nest-article（savehub.cn）配套，但仓库和工具链都是独立的。

## 现在能做什么

- **自动找存档**：按内置预设、Steam 清单、Steam 云存档缓存和安装目录里的引擎特征发现游戏，找不到的可以手动添加。
- **自动整理列表**：只有引擎日志/缓存、没有存档也没有游戏身份的目录不显示；崩溃上报器和已知工具不进列表；同名自动条目优先保留有存档的那份。手动添加、已有快照或自定义分类的条目不受影响。
- **存档位**：把当前备份按游戏存档位整理，过滤配置、日志、缓存和空占位，手动存档与自动存档分开显示。
- **摘要**：支持 JSON、INI、纯文本、.NET、GVAS、KSD/TJS 和 RPG Maker MV/MZ 存档；默认给概况，也能展开全部内容或看原始文字。
- **AI 解读（可选）**：在设置里配置 OpenAI 兼容接口后，可按存档位解读进度并缓存；支持收起、展开和重新解读。不配置、不点击就不联网。
- **备份与恢复**：手动「同步存档」保存当前备份；按存档位或按单个文件恢复。恢复前自动留底，游戏运行时拦截，失败回滚。
- **联机方式与分类**：每款游戏有一条独立的「联机方式」——网游 / 含联机 / 纯单机，长期固定、不能改名删除，左侧单独筛选；玩家自定义分类另算，可自由增删、给游戏挂多个标签。支持按状态、联机方式、分类筛选和搜索。
- **RPG Maker**：识别 MV/MZ 及老引擎的存档目录，修正图标来源并解析存档内容。
- **设置**：主题、存档库位置、AI 接口；数据默认便携存放。

更完整的说明见下方文档。

## 文档

文档站位于 [`docs/`](docs/)，用 VitePress 编写：

- [使用说明](docs/guide/index.md)
- [当前进度](docs/progress.md)
- [发布记录](docs/releases/index.md)
- [发布记录维护](docs/development/releasing.md)

本地预览文档站：

```sh
cd docs
npm install
npm run dev       # http://localhost:5173
npm run build     # 检查死链并构建到 docs/.vitepress/dist
```

## 两条硬规则

- **覆盖前自动留底**：恢复前一定先把本地存档留一份，不靠用户点「是」。留不了就中止，本地存档不动。
- **游戏运行时不写存档**：检测到游戏在运行就拦下恢复；万一写入中途失败，会回滚到原来的存档。

## 数据与隐私

应用默认是便携式的：配置文件 `settings.json` 和存档库默认都在 exe 旁边的 `data` 文件夹里。存档库位置可以在设置里更改到别处，配置文件仍留在原配置目录。默认的 `data` 里包含 `library.json`、`snapshots\`（每份备份一个文件夹和一份 `<id>.json`）、`icons\` 图标缓存和 `ai\` 解读缓存；默认文件夹可以直接拷走，exe 目录写不进去时退回 `%LOCALAPPDATA%\SaveHub`。程序同时只允许开一个实例。

核心功能不联网。AI 解读是可选功能：API Key 只保存在本机设置里；只有配置接口并点击解读时，才会把当前存档位整理出的内容发到所配接口。详见 [AI 解读与隐私](docs/guide/ai.md)。

明确不支持：带内核级反作弊的网游、存档加密的 UWP / Xbox 应用、把存档写在注册表里的非 Unity 老游戏（目前只支持 Windows 上 Unity PlayerPrefs 的 `HKCU\Software` 注册表存档）、存档目录里混着创意工坊内容的游戏。单份存档上限 200 MB。

## 开发

技术栈是 Wails v3 + Go + Vue 3 + TypeScript。需要 Go、Wails v3 CLI（`wails3`）、Node.js 和 WebView2 运行时。

```sh
wails3 dev                 # 开发模式，热更新
wails3 build               # 构建到 bin/save-hub.exe
go test ./internal/...     # Go 侧的测试
```

开发和验证时用 `SAVEHUB_CONFIG_DIR` 把设置文件和默认存储一起指到一个临时目录（要写死存储位置用 `SAVEHUB_DATA_DIR`），不要拿真实存档试。开发约定、命令和发布流程见 [AGENTS.md](AGENTS.md)。
