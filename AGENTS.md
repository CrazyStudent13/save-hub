# SaveHub（save-hub）

> 给 AI 工具的统一入口。动手前先读完本文件。

## 这是什么

游戏存档管理桌面应用（SaveHub 客户端）。与站点项目 nest-article（`E:\gitPro\nest-article`，攻略 + 存档管理 + 分享，域名 savehub.cn）配套，但是独立的仓库、独立的工具链。

- **第一版是单机版**，不登录、不联网：嗅探玩家本机游戏目录里的存档 → 存到应用自己的存储 → 需要时用它覆盖本地存档（覆盖前提示是否备份）。
- 之后才做：登录与云备份（对接 nest-article 服务端）、分享与导入别人的存档。

## 已定的决定（2026-12-24 与用户敲定）

- 技术栈：Wails v3 + Go + Vue 3 + TypeScript。不用 Electron、Rust、Tauri；不并入 nest-article 的 monorepo。
- 平台：Windows 优先；Mac 要支持，放到后面做；Linux 不做。
- 界面：用网页技术画（系统 WebView 渲染）。要求简洁实用、不花哨，像传统桌面工具；安装包要小。
- 登录（以后做）：用传统的应用内账号密码方式。
- 存档模型：每款游戏底下留一份「当前备份」（整套存档目录），界面把当前备份里的每个存档文件一行行列出来；旧的整套备份进留底。不再在界面上摆很多存档位。
- 同步：只做手动备份，不做自动备份。

## 第一版必须守的两条

- **覆盖前自动留底**：恢复或覆盖本地存档前，自动把当前存档留一份，不能依赖用户点「是」。
- **游戏运行时不写存档**：检测到游戏在跑就拦住，或写入失败时回滚。

## 为日后对接留的余地

- 本地快照固定为「一个文件夹 + 一份元数据」（游戏、插槽、时间、大小、哈希），文件夹里直接放当时存档目录的文件；以后要上传时再打包。
- 本地的游戏条目留一个外部标识（如 Steam AppID），以后才能对上服务端的游戏列表。
- 存档位置预设先内置在应用里，以后改成从服务端拉。

## 已知事实（2026-12-24 实测或查证）

- Windows 上存档常见位置：`%USERPROFILE%\AppData\LocalLow\<厂商>\<游戏>`（Unity 游戏）、Steam 的 `userdata\<账号>\<appid>\remote`、`Documents\My Games`、`Saved Games`、`%APPDATA%`。
- 存档体积很小：在用户本机扫到 32 个游戏的存档目录，近六成不到 100 KB，七成多不到 1 MB，最大 41.6 MB。特别大的只出现在模拟经营、大战略、重 mod 的游戏里（可到几百 MB）。所以单份存档设一个上限（如 200 MB）就够，不需要断点续传。
- 一个存档目录里常有多个存档位、游戏自己的多代 `.bak` 和日志。按整个目录存一份是合理的，不必拆到存档位。
- 明确不支持的游戏类型：带内核级反作弊的网游、存档加密的 UWP / Xbox 应用、把存档写在注册表里的老游戏、存档目录里混着创意工坊内容的。

## 本机环境（用户的 Windows 开发机，2026-12-24 已装好）

- Go 1.27.5，用户级安装：`%LOCALAPPDATA%\Programs\Go\bin`。模块代理 `GOPROXY=https://goproxy.cn,direct`（用 `go env -w` 写的）。
- Wails CLI v3.2.0：`%USERPROFILE%\go\bin\wails3.exe`。两个目录都已加进用户 PATH，新开的终端才生效。
- 没继承用户 PATH 的 shell（某些工具自带的终端就是这样）里 `go`、`wails3` 会找不到，要先手动加：`export PATH="$(cygpath -u "$LOCALAPPDATA")/Programs/Go/bin:$(cygpath -u "$USERPROFILE")/go/bin:$PATH"`。在 Git Bash 里必须用这种 `/c/Users/...` 形式，直接写 `C:\Users\...` 不生效。
- WebView2 运行时 147 已有。npm 10.9.7，registry 是 npmmirror。
- 没装的可选项：NSIS（打安装包时才需要）、签名工具。
- 网络受限：Go 模块走 goproxy.cn，npm 走 npmmirror，GitHub 时通时不通。
- git 全局配置里 `core.autocrlf=true`，换行符警告属正常；全局 `user.name` 是真名，不要用。

## 常用命令（仓库根目录）

- `wails3 dev`：开发模式，热更新，前端开发服务器端口 9245。
- `wails3 build`：构建到 `bin/save-hub.exe`（已验证约 11 MB，可启动）。
- `wails3 doctor` 检查依赖；`wails3 task --list` 列出全部任务。
- 前端在 `frontend/`，用 npm。Go 侧的绑定会生成到 `frontend/bindings/`，需要提交。
- 改了 `internal/service` 里给前端用的方法或模型后，`wails3 build` 会自动重新生成绑定；只想生成绑定就跑 `wails3 generate bindings -clean=true -ts -i`。只给 Go 侧用、不该让前端调的方法，在注释里加一行 `//wails:ignore`（斜杠后不能有空格）。
- 前端单独做类型检查：在 `frontend/` 里跑 `npx vue-tsc --noEmit`。
- `go test ./internal/...` 跑 Go 侧的测试；`GOOS=darwin go vet -tags purego . ./internal/...` 顺手确认 Mac 目标也还能编译（Wails 在 Mac 上要求开 CGO 或带 `purego` 标签，所以这里要带上标签）。
- `SAVEHUB_CONFIG_DIR=<目录>` 把设置文件和默认存储一起指到别的目录，开发和验证时用这个隔离，不会碰用户真实的数据。要写死存储位置（设置里也不能改）用 `SAVEHUB_DATA_DIR=<目录>`。
- 应用默认是「便携模式」：配置（settings.json）和存档库默认都在 exe 旁边的 `data` 目录里，图标缓存在 `data\icons`。exe 目录写不进去才退回 `Local\SaveHub`。首次用便携目录时会把老位置已有的库复制过来（原件保留），所以开发构建时 `bin\data`、`build\bin\data` 会冒出来，都已 gitignore，别删了用户的库。
- `SAVEHUB_REAL_SCAN=1 go test ./internal/scan -run RealMachine -v`：在本机实扫一遍并打印结果，用来调整嗅探规则时看效果。结果取决于这台机器装了什么，所以这个测试不做断言。
- 改了 `build/config.yml` 的 `info` 后，跑 `wails3 task common:update:build-assets`。
- 应用图标：`build/appicon.svg` 是源文件，用 SVG 渲染器（比如 npm 包 `@resvg/resvg-js`）渲染成 1024×1024 的 `build/appicon.png`。`build/windows/icon.ico` 和 `build/darwin/icons.icns` 由构建任务从它生成，不入库，不要手动改。

## 约定

- 提交作者名用仓库级配置的 `crazystudent13`，**不要用真名**，也不要改全局配置。
- 提交信息沿用 nest-article 的规范：中文 Conventional Commits，`<type>(<scope>): <主题>`，首行不超过 72 字符、无破折号、无 AI 署名，正文空一行后逐条用 `- `；一条提交只做一件事。type 白名单同 nest-article（`feat` `fix` `refactor` `perf` `style` `docs` `test` `chore` `revert`）。scope 暂定 `app`（Go 侧）、`frontend`、`repo`，用户可以调整。细则见 [.agents/skills/commit/SKILL.md](.agents/skills/commit/SKILL.md)，用户说「提交」时按它来。仓库带 `.githooks/commit-msg` 自动校验提交信息（新克隆执行 `git config core.hooksPath .githooks` 启用；在 `frontend/` 里 `npm install` 的 `prepare` 也会自动设置，所以第一次构建后即生效）。
- 只在本地提交。推送、发版要用户另行发话。
- 命名要简洁（kebab-case）。界面偏好小圆角，不喜欢胶囊形（用户在 nest-article 里的一贯要求）。

## 当前进度

- 2026-12-24：项目骨架由 `wails3 init` 生成，构建通过，`bin/save-hub.exe` 和 `wails3 dev` 都已验证能起来。
- 2026-12-25：第一版（单机版）做完。
  - 能做的事：启动时嗅探本机存档目录并列出游戏；每款游戏有插槽，手动备份到插槽；从插槽或留底恢复到本地；手动添加、移除游戏；插槽和留底的管理；搜索。
  - 两条硬规则都落实了，并且有测试盯着：恢复前必先留底，留不了就中止、本地不动；检测到游戏在运行就拦下恢复，换入失败会回滚。
  - Go 侧在 `internal/`，按职责分包：`archive`（复制、校验、列文件、从文件里认文字）、`store`（索引和快照存储）、`scan`（嗅探：规则、噪音名单、预设、Steam 清单、各平台目录）、`gameproc`（运行检测）、`config`（设置文件）、`service`（给前端的操作，绑定的入口）。前端入口是 `frontend/src/App.vue`，经 `frontend/src/api.ts` 调用绑定。
  - 应用存储默认在 `%LOCALAPPDATA%\SaveHub`：一个 `library.json` 加 `snapshots\` 下成对的 `<id>` 文件夹（当时存档目录里的原样文件）和 `<id>.json`（元数据）。设置文件是同目录的 `settings.json`。
  - 验证情况：五个包都有单元测试；用隔离数据目录和一个假游戏做过端到端验证，没有碰过真实存档。
  - 还没做的：Mac 只是保证能编译，没有实际支持；深色主题的样式写了，但没实际看过效果；每次刷新都全量统计每个存档目录的大小，特别大的目录会慢。
- 2026-12-26：仓库整理，为首次推送做准备。
  - 清掉了 Wails 模板里用不到的东西：Android、iOS、Linux、Docker 的构建脚手架和对应任务，约 5 MB 的模板图标与 DMG 素材。`build/` 下只留 Windows 的构建配置，以及以后做 Mac 用的 `darwin/` 配置；别再把那几套脚手架加回来。
  - `darwin/` 的 DMG 打包任务还引用着已删除的三张美术图，做 Mac 版时要换成自己的素材。
  - 换上了自己的应用图标：软盘的标签位置是游戏手柄的方向键。
  - 加入提交信息校验钩子 `.githooks/commit-msg`。
  - 已关联远端 `origin`（GitHub 上的 CrazyStudent13/save-hub）。还没有推送，推送要用户发话。
- 2026-12-26：按用户试用后的反馈，加了分类、可换的存放位置、设置窗口和主题，并打磨了界面细节。
  - **设置文件**：`internal/config` 管 `settings.json`（记存档库位置和主题），固定放在配置目录（`%LOCALAPPDATA%\SaveHub`），不跟着数据目录搬。启动时数据目录的决定顺序：`SAVEHUB_DATA_DIR`（写死，界面不让改）→ 设置里的 `dataDir` → 默认位置。设置写不进去时改动只在本次运行内有效。
  - **更改存放位置**：`internal/service/storage.go`。候选位置先过 `CheckDataDir`（拒绝和存档目录互相包含、不可写、盘符根目录等），然后要么直接切换、要么搬迁；搬迁先复制并逐份校验，设置保存成功后才接过来，最后才删旧位置，中途出错旧库原样、新位置半成品清掉。更换期间不接备份和恢复。界面上整条流程做在设置窗口的存储页里。
  - **分类**：像贴标签，一个游戏可挂多个。`library.json` 里有分类总名单（名字就是身份，顺序即显示顺序）和每款游戏的分类名单；改名连带游戏里的引用，删除只摘标签。分类操作不走全量刷新，前端直接改本地状态，只有 `ListCategories` 这种读索引的轻量调用。
  - **单实例**：Wails 的 `SingleInstance`，再次启动时把已开的窗口调到前面。
  - **主题**：前端把实际主题写在根元素 `data-theme` 上（`frontend/src/theme.ts`），深色变量只在深色时生效；跟随系统时监听系统的切换。窗口背景色由 Go 侧跟着换。
  - 前端新增：`SettingsDialog`（存储/外观/账号/关于）、`CategoryManager`（管理分类）、`CategoryMenu`（勾选分类的小面板）、`ContextMenu`（右键菜单和「更多」）、`focus.ts`（弹窗内的焦点约束）。
  - 验证情况：`internal/config`、`internal/store`、`internal/service` 的分类/设置/搬迁都有单元测试（游戏名用虚构的）；用 `SAVEHUB_CONFIG_DIR` 隔离跑过真实界面，搬过位置、换过主题、建过分类，都截图核对过。
- 2026-12-26：便携数据目录和游戏图标。
  - **便携数据目录**：`internal/config` 的默认位置改为 exe 旁边的 `data`（写不进去退回 `Local\SaveHub`），`SeedPortable` 首次使用时把老位置的库复制过来。图标的来源链在 `internal/service/icons.go`：游戏自带的 InstallDir（Steam 清单、注册表已安装程序，见 `internal/scan/uninstall_windows.go`）→ 按名字在磁盘前三层里猜（`internal/scan/guess_windows.go`，全名相等优先，唯一包含其次，多了不要）。图标提取在 `internal/icon`（SHDefExtractIcon + HICON 转 PNG，只支持 Windows）。缓存在 `<数据目录>\icons\<游戏ID>.png`，经 `main.go` 的资源中间件以 `/icons/<id>.png` 提供给界面；没有图标的游戏 `iconUrl` 为空，界面显示首字占位块。覆盖情况取决于游戏安装目录的名字能否对上存档目录的名字（本机约三分之一），这是已知的诚实限制。
- 2026-12-26：列表刷新提速。
  - 实测过慢的原因：大头不是统计目录本身（45 款游戏一遍才约 50 毫秒），而是所有统计一个接一个串着等，加上每次嗅探把列表算了两遍。改法是并发：`ListGames` 里各款游戏的统计互不依赖，最多 8 路一起做（`service.go` 的 `viewWorkers`）；`Refresh` 不再随结果附完整列表（`RefreshResult` 去掉了 `games` 字段），前端随后自会调 `ListGames`。本机实测一遍从约 86 毫秒降到约 36 毫秒，冷启动差距更大。
  - 统计结果只给界面看，备份和恢复的安全检查（留底、拦运行）都是动手前当场另查的，不依赖列表数字，所以并发不影响那两条硬规则。
  - 本机没有 gcc，`go test -race` 跑不了（竞态检测需要 C 编译器），并发正确性靠「每个 goroutine 只写自己的下标、共享数据走锁或只读」来保证。
- 2026-12-27：存档这一块按用户想法继续做。
  - **同步存档**：存档标题行上的按钮，把游戏此刻的整个存档目录存成当前备份；本地存档和当前备份一样就不重复存（按内容哈希比，不看修改时间），旧的当前备份自动进留底。每款游戏底下只留一个存档位装当前备份，界面不再显示存档位，也不再要「添加存档」和很多空行。
  - **外层直接列出每个存档文件**：主界面的「存档」把当前备份里的文件一个个列出来（一行一个：名字、修改时间、大小），每行直接点「恢复」只把这个文件放回游戏；点「文字」就地展开这个文件里能认出来的文字。放回前照样先把当前整套存档自动留底，游戏在运行就拦住，换入失败全部换回。原来的单个备份「全部恢复 / 删除」收在「当前备份」这一行里；「单独恢复…」挑文件的弹窗只留给留底用。
  - **不再打压缩包**：一份快照就是一个文件夹 `snapshots\<id>\`，里面直接放当时的存档文件，旁边的 `<id>.json` 是元数据。`Snapshot.Hash` 按相对路径、大小和文件内容算，不含修改时间。旧版 zip 备份在 `store.Open` 时自动迁移（先核对旧 zip 哈希，解到 `<id>\`，索引写成功才删旧 zip，坏包留着不删）；旧版很多存档位也一并收成一个当前备份存档位，其他放过的备份转成留底。索引版本升到 4。`internal/archive` 的 zip 解压只留给迁移用。
  - **看文件里的文字**：`SnapshotFileText` 能读出文件里能认出来的文字（UTF-8 / UTF-16，控制字符当分隔，最多看前 256 KB、显示前 1200 字），只读，不按游戏解析；外层每行的「文字」和留底弹窗都用它，认不出文字时提示可能不是文本格式。
  - 验证情况：Go 测试、`vue-tsc`、Mac vet 都通过；用一份真实存档库副本验证过迁移（46 款游戏、存档位各剩一个、当前备份里的文件能逐个列出来，没动原库）；用无界面预览截过外层列表、展开文字、深色、窄窗口、游戏运行中的效果。
- 下一步：用户试用这一版，按反馈调整嗅探规则和预设（`internal/scan/` 里的 `noise.go`、`preset.go`）。登录与云备份在这之后。
