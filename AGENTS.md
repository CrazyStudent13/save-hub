# SaveHub（save-hub）

> 给 AI 工具的统一入口。动手前先读完本文件。当前进度和未完成事项以 [docs/progress.md](docs/progress.md) 为准，版本历史在 [docs/releases](docs/releases/index.md)，**不要把流水账追加到本文件**。

## 这是什么

游戏存档管理桌面应用（SaveHub 客户端）。和站点项目 nest-article（savehub.cn，攻略 + 存档管理 + 分享）配套，但仓库和工具链独立。

- 当前核心本地功能离线可用；内置 AI 解读是可选功能：不配置接口不联网；配置后点击解读，会把当前存档位整理出的内容发给所配接口。账号登录与注册已接入 nest-article 客户端接口（默认本地服务），不登录也能使用本地功能；云备份、上传和分享还没做。
- 之后的阶段：云备份（对接 nest-article 服务端）、分享与导入别人的存档。
- 面向用户的功能、当前进度和版本记录放在 [docs/](docs/index.md)，不用在这里重复。

## 已定方向

- 技术栈：Wails v3 + Go + Vue 3 + TypeScript。不用 Electron、Rust、Tauri；不并入 nest-article 的 monorepo。
- 平台：Windows 优先；Mac 要支持，放到后面做；Linux 不做。
- 界面：网页技术画（系统 WebView 渲染），简洁实用、像传统桌面工具；安装包要小；小圆角，不喜欢胶囊形。
- 登录：传统应用内账号密码方式，已接入 nest-article 客户端接口；模块在 `internal/auth`、`internal/service/auth.go` 和 `views/src/auth/`。开发模式可修改登录服务地址，正式包隐藏入口。
- 存档模型：每款游戏留一份「当前备份」（整套存档目录），旧的整套备份进留底；界面按存档位展示，另有「自动存档」「其他文件」「按文件查看」。0 字节文件不算存档位。
- 同步：只做手动备份，不做自动备份。
- 存储分三处，设置 → 存储按「基础数据 / 游戏位置 / 存档位置」三段折叠板：基础数据是存档库所在的地方（索引、图标、AI 缓存）；游戏位置是集中放游戏文件夹的地方，嗅探时按「添加游戏」的同一套规矩认出里面的子文件夹；详情页「移到游戏位置…」可以把非 Steam、未运行的游戏一键搬进来（复制、逐文件校验、记录改好之后才删旧文件夹，装在安装目录里的存档路径随前缀一起改、槽位顺序不动；游戏运行时不搬）；存档位置是备份存档的家，可添加多个、可整体集中（ChangeSavesDir）。游戏位置默认是主位置旁边的 `common` 文件夹（启动时建好，不存进设置、永不为空），玩家可以自己设到别处；存档目录严格在游戏位置里面的算例外，允许备份和恢复（备份在相邻的 snapshots，不会打进去），游戏位置本身和它之外的主位置地盘照旧拒绝；游戏位置和任何存放位置不许互相包含，两边检查都要拦。
- 联机方式（网游 / 含联机 / 纯单机）由 `internal/gamemode` 按静态名单判定，长期固定，每个游戏恰好一种；界面把它做成独立的「联机方式」筛选，不混进玩家自定义分类（分类下拉、分类树和分类管理都只处理自定义分类）。没命中名单的游戏按纯单机处理，所以新网游需要补名单。
- 自动条目的收录与去重：自动候选只有「有实际存档」或有强身份（预设、Steam AppID、已知网游/含联机名单、带真实 exe 的安装目录）才显示；崩溃上报器和已知工具不进列表；同名自动条目优先保留有存档的一份，两条都有真实存档时都保留；刷新时清理旧的自动弱条目。手动添加、已有快照或自定义分类的条目永远不动。规则在 `internal/scan/noise.go` 和 `internal/service/library_filter.go`。
- 发版与进度记录：未完成事项只改 `docs/progress.md`，收版本时新增 `docs/releases/vX.Y.Z.md` 并同步版本号；文档站自动生成时间线和版本一览。细则见 [发布记录维护](docs/development/releasing.md)。

## 第一版必须守的两条

- **覆盖前自动留底**：恢复或覆盖本地存档前，自动把当前存档留一份，不能依赖用户点「是」。留不了就中止，本地存档保持原样。
- **游戏运行时不写存档**：检测到游戏在跑就拦住，或写入失败时回滚。

## 为日后对接留的余地

- 本地快照固定为「一个文件夹 + 一份元数据」（游戏、插槽、时间、大小、哈希），文件夹里直接放当时存档目录的文件；以后要上传时再打包。
- 本地的游戏条目留一个外部标识（如 Steam AppID），以后才能对上服务端的游戏列表。
- 存档位置预设先内置在应用里，以后改成从服务端拉。

## 明确不支持的

带内核级反作弊的网游、存档加密的 UWP / Xbox 应用、把存档写在注册表里的非 Unity 老游戏（目前只支持 Windows 上 Unity PlayerPrefs 的 `HKCU\Software` 注册表存档）、存档目录里混着创意工坊内容的游戏。单份存档上限 200 MB。

## 本机环境

- Windows 开发机，仓库在当前工作区。Go 1.27.5 用户级装在 `%LOCALAPPDATA%\Programs\Go\bin`，模块代理 `GOPROXY=https://goproxy.cn,direct`。
- Wails CLI v3.2.0 在 `%USERPROFILE%\go\bin`，和 `go.mod` 里的版本一致。Node 22 / npm 10；WebView2 已有。
- 没有 gcc（不能跑 `go test -race`）、没有 NSIS 和签名工具。npm 实际走 npmmirror，GitHub 时通时不通。
- `core.autocrlf=true`；检出的 Go 文件是 CRLF，所以只对改过的文件跑 `gofmt -w`，不要对整个目录跑 `gofmt -l`。
- 提交身份用仓库级配置 `crazystudent13 <crazystudent13@foxmail.com>`；不要用真名或 QQ 邮箱，也不要改全局配置。

## 常用命令（仓库根目录）

- `wails3 dev`（开发，前端端口 9245）；`wails3 build`（构建到 `bin/save-hub.exe`）；`wails3 doctor`。
- `go test ./internal/...`；`go vet . ./internal/...`；Mac 编译检查：`$env:GOOS='darwin'; go vet -tags purego . ./internal/...; Remove-Item Env:GOOS`。
- 前端在 `views/`，用 npm；类型检查：`cd views; npx vue-tsc --noEmit`。
- 改了 `internal/service` 给前端用的方法或模型后，`wails3 build` 会重新生成 `views/bindings/`，需要提交；只想生成绑定用 `wails3 generate bindings -clean=true -d views/bindings -ts -i`。不暴露给前端的方法在注释里加 `//wails:ignore`。
- `SAVEHUB_CONFIG_DIR=<目录>`：设置和默认存储都隔离到别处，验证时用；要写死存档库用 `SAVEHUB_DATA_DIR=<目录>`。
- 默认便携：配置和存档库都在 exe 旁边的 `data`（写不进去才退回 `%LOCALAPPDATA%\SaveHub`）；`bin\data` 是当前存档库，**不要删**，也已 gitignore。
- 只读实扫：`$env:SAVEHUB_REAL_SCAN='1'; go test ./internal/scan -run RealMachine -v`（结果取决于本机装了什么，不做断言）。
- 改了 `build/config.yml` 的 `info` 后跑 `wails3 task common:update:build-assets`；发版时同步改 `internal/service/settings.go` 的 `Version` 常量。应用图标源文件是 `build/appicon.svg`；`build/windows/icon.ico`、`build/darwin/icons.icns` 由构建生成，不入库。
- 文档站（`docs/` 自己一个 npm 项目，和 views 分开）：在 `docs/` 里 `npm install`、`npm run dev`（http://localhost:5173）、`npm run build`（会检查死链）。改了 `docs/` 后至少跑一次 build。

## 代码结构

- `internal/`：`archive`（复制/校验/读文件头）、`auth`（账号登录与注册客户端）、`store`（索引与快照）、`scan`（嗅探、Steam 清单、RPG Maker）、`saves`（存档位与误报过滤）、`summary`（摘要与格式解析）、`gamemode`（三种联机方式判定）、`gameproc`（运行检测）、`config`（设置与存储位置）、`icon`（图标提取）、`trash`（放进系统回收站）、`service`（前端绑定入口，含账号与 AI 解读）。
- `views/`：Vue 3 + Vite 前端，经 `views/src/api.ts` 调用绑定；绑定在 `views/bindings/`。
- `docs/`：VitePress 文档站、进度、发布记录；`docs/releases/vX.Y.Z.md` 是发布记录的唯一来源，不另设 `CHANGELOG.md`。
- `build/`、`scripts/`、`.agents/`、`.githooks/`：构建、提交信息校验和技能。提交规则见 [.agents/skills/commit/SKILL.md](.agents/skills/commit/SKILL.md)。

## 约定

- 提交信息按 `.agents/skills/commit/SKILL.md`：中文 Conventional Commits，`<type>(<scope>): <主题>`，首行 ≤72 字符、无破折号、无 AI 署名，正文空一行后逐条 `- `。scope 只用 `app`（Go 侧）、`views`（视图层）、`repo`（文档、构建、仓库级）；`docs/` 改动归 `repo`。`.githooks/commit-msg` 已启用，`git commit -F` 提交，不绕过校验，不用 `git add -A`。每次提交前按 commit skill 检查敏感信息和应忽略的文件。
- 只在本地提交；用户没明确发话时**不 push、不打 tag、不部署、不改已有历史**。用户说「提交」就是只提交。
- `bin\save-hub.exe` 是唯一的运行入口，`bin\data` 是当前存档库。构建后只保留这一个 exe 和 `bin\data`，不要留下 `bin\fix`、`save-hub-old.exe` 等副本；用户已授权本机测试时可以直接关闭正在运行的旧窗口，替换后重新打开最新版。
- 删用户本机上的存档目录一律走回收站（`internal/trash`）：放不进回收站就报错停下，不许改成直接删；只有 SaveHub 自己数据目录里的备份、缓存才直接删。
- 发布记录、README 和 AGENTS 三处不要互相抄流水账：README 是项目门面，AGENTS 是规则和命令，`docs/` 是用户手册、进度和历史版本。
- 新功能完成后把它从 `docs/progress.md` 的未完成清单移走；收版本时写 `docs/releases/vX.Y.Z.md`，版本号对齐 `build/config.yml`，并由用户决定是否打标签和推送。
- 不把临时脚本、真实存档库、API Key、账号标识、真实 SteamID 或本机个人路径提交进仓库。验证用隔离目录，不碰用户真实存档。
