# SaveHub（save-hub）

> 给 AI 工具的统一入口。动手前先读完本文件。

## 这是什么

游戏存档管理桌面应用（SaveHub 客户端）。与站点项目 nest-article（`F:\githubPro\nest-article`，攻略 + 存档管理 + 分享，域名 savehub.cn）配套，但是独立的仓库、独立的工具链。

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

## 本机环境（用户的 Windows 开发机，2026-12-27 换机器后重装并核对过）

- 仓库在 `F:\githubPro\save-hub`。Go 1.27.5，用户级安装：`%LOCALAPPDATA%\Programs\Go\bin`（从 golang.google.cn 下 zip 解压到位，sha256 核对过官方值）。模块代理 `GOPROXY=https://goproxy.cn,direct`（用 `go env -w` 写的）。
- Wails CLI v3.2.0：`%USERPROFILE%\go\bin\wails3.exe`（`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0`，和 go.mod 里的版本一致）。两个目录都已加进用户 PATH，新开的终端才生效。
- 没继承用户 PATH 的 shell（某些工具自带的终端就是这样）里 `go`、`wails3` 会找不到，要先手动加：`export PATH="$(cygpath -u "$LOCALAPPDATA")/Programs/Go/bin:$(cygpath -u "$USERPROFILE")/go/bin:$PATH"`。在 Git Bash 里必须用这种 `/c/Users/...` 形式，直接写 `C:\Users\...` 不生效。
- WebView2 运行时 159 已有。Node 22.22.2，npm 10.9.7；npm 自己配的 registry 是默认的 npmjs.org，但 `views/package-lock.json` 里锁的是 npmmirror 的地址，装依赖实际走 npmmirror。
- 没装的可选项：NSIS（打安装包时才需要）、签名工具。也没有 gcc，所以 `go test -race` 跑不了。
- 网络受限：Go 模块走 goproxy.cn，npm 走 npmmirror，GitHub 时通时不通。
- `core.autocrlf=true` 在 Git 的系统配置里，换行符警告属正常；这台机器上全局 `user.name` 就是 `crazystudent13`（仓库级没单独设），提交照「约定」用它，不要改全局配置。检出的 Go 文件是 CRLF，所以对整个目录跑 `gofmt -l` 会把所有文件都列出来，那不是格式问题；只对改过的文件跑 `gofmt -w`（会写成 LF，提交时 git 本来就规范成 LF，不产生差异）。

## 常用命令（仓库根目录）

- `wails3 dev`：开发模式，热更新，前端开发服务器端口 9245。
- `wails3 build`：构建到 `bin/save-hub.exe`（已验证约 11 MB，可启动）。
- `wails3 doctor` 检查依赖；`wails3 task --list` 列出全部任务。
- 前端在 `views/`，用 npm。Go 侧的绑定会生成到 `views/bindings/`，需要提交。
- 改了 `internal/service` 里给前端用的方法或模型后，`wails3 build` 会自动重新生成绑定；只想生成绑定就跑 `wails3 generate bindings -clean=true -d views/bindings -ts -i`（`-d` 不能省：wails3 的默认输出目录写死是 `frontend/bindings`）。只给 Go 侧用、不该让前端调的方法，在注释里加一行 `//wails:ignore`（斜杠后不能有空格）。
- 前端单独做类型检查：在 `views/` 里跑 `npx vue-tsc --noEmit`。
- `go test ./internal/...` 跑 Go 侧的测试；`GOOS=darwin go vet -tags purego . ./internal/...` 顺手确认 Mac 目标也还能编译（Wails 在 Mac 上要求开 CGO 或带 `purego` 标签，所以这里要带上标签）。
- `SAVEHUB_CONFIG_DIR=<目录>` 把设置文件和默认存储一起指到别的目录，开发和验证时用这个隔离，不会碰用户真实的数据。要写死存储位置（设置里也不能改）用 `SAVEHUB_DATA_DIR=<目录>`。
- 应用默认是「便携模式」：配置（settings.json）和存档库默认都在 exe 旁边的 `data` 目录里，图标缓存在 `data\icons`。exe 目录写不进去才退回 `Local\SaveHub`。首次用便携目录时会把老位置已有的库复制过来（原件保留），所以开发构建时 `bin\data`、`build\bin\data` 会冒出来，都已 gitignore，别删了用户的库。
- `SAVEHUB_REAL_SCAN=1 go test ./internal/scan -run RealMachine -v`：在本机实扫一遍并打印结果，用来调整嗅探规则时看效果。结果取决于这台机器装了什么，所以这个测试不做断言。
- 改了 `build/config.yml` 的 `info` 后，跑 `wails3 task common:update:build-assets`。
- 应用图标：`build/appicon.svg` 是源文件，用 SVG 渲染器（比如 npm 包 `@resvg/resvg-js`）渲染成 1024×1024 的 `build/appicon.png`。`build/windows/icon.ico` 和 `build/darwin/icons.icns` 由构建任务从它生成，不入库，不要手动改。

## 约定

- 提交作者名用仓库级配置的 `crazystudent13`，**不要用真名**，也不要改全局配置。
- 提交信息沿用 nest-article 的规范：中文 Conventional Commits，`<type>(<scope>): <主题>`，首行不超过 72 字符、无破折号、无 AI 署名，正文空一行后逐条用 `- `；一条提交只做一件事。type 白名单同 nest-article（`feat` `fix` `refactor` `perf` `style` `docs` `test` `chore` `revert`）。scope 暂定 `app`（Go 侧）、`frontend`、`repo`，用户可以调整。细则见 [.agents/skills/commit/SKILL.md](.agents/skills/commit/SKILL.md)，用户说「提交」时按它来。仓库带 `.githooks/commit-msg` 自动校验提交信息（新克隆执行 `git config core.hooksPath .githooks` 启用；在 `views/` 里 `npm install` 的 `prepare` 也会自动设置，所以第一次构建后即生效）。
- 只在本地提交。推送、发版要用户另行发话。
- 命名要简洁（kebab-case）。界面偏好小圆角，不喜欢胶囊形（用户在 nest-article 里的一贯要求）。

## 当前进度

- 2026-12-24：项目骨架由 `wails3 init` 生成，构建通过，`bin/save-hub.exe` 和 `wails3 dev` 都已验证能起来。
- 2026-12-25：第一版（单机版）做完。
  - 能做的事：启动时嗅探本机存档目录并列出游戏；每款游戏有插槽，手动备份到插槽；从插槽或留底恢复到本地；手动添加、移除游戏；插槽和留底的管理；搜索。
  - 两条硬规则都落实了，并且有测试盯着：恢复前必先留底，留不了就中止、本地不动；检测到游戏在运行就拦下恢复，换入失败会回滚。
  - Go 侧在 `internal/`，按职责分包：`archive`（复制、校验、列文件、从文件里认文字）、`store`（索引和快照存储）、`scan`（嗅探：规则、噪音名单、预设、Steam 清单、各平台目录）、`gameproc`（运行检测）、`config`（设置文件）、`service`（给前端的操作，绑定的入口）。前端入口是 `views/src/App.vue`，经 `views/src/api.ts` 调用绑定。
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
  - **主题**：前端把实际主题写在根元素 `data-theme` 上（`views/src/theme.ts`），深色变量只在深色时生效；跟随系统时监听系统的切换。窗口背景色由 Go 侧跟着换。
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
- 2026-12-27：换机器、重装工具链，前端目录改名为 `views/`。
  - **环境**：仓库挪到 `F:\githubPro\save-hub`，是新克隆；Go 和 wails3 是这天重装的，细节见「本机环境」。新克隆里提交钩子没启用，已执行 `git config core.hooksPath .githooks`。
  - **改名**：`frontend/` → `views/`，用 `git mv`，32 个入库文件都是纯重命名。目录名全小写。在 Windows 上只改大小写的重命名要分两步（先改成临时名，再改成目标名），直接 `git mv Views views` 会报 `Permission denied`。只动目录和指向它的配置：`main.go` 的 embed（`all:views/dist`）、`build/Taskfile.yml` 里各前端任务的 `dir` 和 `generate:bindings` 的来源与产物路径、`build/config.yml` 的 dev 忽略名单、`.gitignore`、`.gitattributes`、本文件和提交规范里的路径。
  - **一个必须知道的坑**：`wails3 generate bindings` 的输出目录参数是 `-d`，默认值写死是 `frontend/bindings`，所以 Taskfile 和手动生成绑定的命令里都显式带了 `-d views/bindings`。任务名（`common:build:frontend`、`common:dev:frontend`、`install:frontend:deps` 等）是 wails3 CLI 按名字调用的，没改；提交的 scope 仍是 `frontend`；npm 包名也还是 `frontend`。
  - 验证情况：`vue-tsc`、`go vet`、`go test ./internal/...`、Mac vet 都通过；改名前后各构建了一次，`bin/save-hub.exe` 大小相同（约 11 MB），两次都用隔离配置目录启动过，窗口、WebView2、嗅探和图标缓存都正常。
- 2026-12-27：修了「没运行的游戏显示在运行」。
  - **现象**：荒野大镖客 2 没开却一直显示「正在运行」。原因是扫描时把安装目录里三层以内的所有 exe 名都并进了 `ExeNames`，检测时一律按进程名认；它的目录里有 `x64\crashpad\release\crashpad_handler.exe`，而 QQ 和搜狗输入法各有一个同名的崩溃上报进程常驻。
  - **改法**：进程名分两档。`ExeNames` 只放预设、引擎提示和用户给的，名字对上就算；安装目录里翻到的放在新字段 `InstallExes`，拿得到进程路径时只看路径在不在安装目录里，拿不到路径才按名字算，而且通用名字永远不按名字算（名单在 `internal/gameproc/generic.go`：崩溃上报、安装包、`launcher.exe` 这类）。挑拣统一在 `gameproc` 里做，`scan.ExesIn` 只负责收集。
  - **旧库自动迁移**：`service.splitDiscoveredExes`，借旧条目 `InstallExes` 为 nil 只做一次：安装目录里找得到的名字从 `ExeNames` 挪到 `InstallExes`，预设的名字随后由 `mergeInto` 补回。新条目这一栏一律是数组，别写成 null。手动指定安装目录时顺带记下目录里的 exe。
  - 验证情况：`gameproc`、`scan`、`service` 都有回归用例，含端到端的一条（旧存法加 QQ 的 crashpad 路径，刷新后不再算运行，游戏自己跑起来才算）。在本机真实进程表上，旧规则对荒野大镖客 2 报 `[crashpad_handler.exe]`，新规则为空；拿真实库的只读副本（53 款）跑过，只有这一款受影响。
- 2026-12-27：给存档文件加了通用的「摘要」。
  - **是什么**：当前备份里每个文件行上的按钮从「文字」改成「摘要」，留底弹窗里也一样。点开就地展开（弹窗里是选中文件后在下方显示），看到这个文件大概存了什么：折叠树，标量一行一个「字段 值」，列表和对象收起时给「N 项」加前几项的一句话预览，点开逐层展开。认格式只看文件本身的样子，不针对哪款游戏。
  - **新包 `internal/summary`**，认四种格式：JSON（按令牌顺序读，保留键的顺序；读到一半出错就把已读的部分给出来，注明「摘要可能不完整」）；INI（`[小节]` 加 `键=值`，要求键值行占绝大多数且键不怎么重复，日志、一行一条的 JSON、网页标记不算）；纯文本（只给前 200 行、前 4000 字）；.NET BinaryFormatter（NRBF）。认不出格式不算错：`Format`/`Root` 为空、`Note` 说明，界面给「看原始文字」作为退路。
  - **NRBF 的教训**：记录类型编号按 [MS-NRBF] 规范来（1 ClassWithId、2/3 只有名字的类、4/5 带成员类型的类、6 字符串、7 数组、8 原始值、9 引用、10 Null、11 结束、12 库、13/14 批量 Null、15 原始值数组、16/17 对象/字符串数组）。实测 Unity 老 Mono 运行时和规范有四处不同：`BinaryTypeEnum.Class` 的成员类型信息多一个库 ID；`BinaryArray` 一维也写维数；`decimal` 写 8 字节而不是字符串；对象 ID 可以为负。读的时候两种写法都试，谁读完全程用谁，都不完整就取读得最远的那个。字典/哈希表按「键 → 值」展示，类是带名字段的对象，字符串和原始值数组按标量列表展示。
  - **整篇像编码数据的不算纯文本**：开头一段里 ≥60% 的非空白字符落在长度 ≥32、只由 ASCII 字母数字和 `+ / = _ -` 组成的串里（整段 base64、长 hex 串之类），按认不出格式处理。正常文字里夹一两个长串（网址、令牌）或整段中文没空格都不受影响；INI 里一个字段值很长也还是 INI。这是为了不让一堵 base64 乱码占满界面。
  - **上限**：最多只读文件开头 16 MB；树深 8 层、一个容器最多列 60 项、字符串最多 80 字、一句话预览最多 6 项、整棵树最多 2 万节点；纯文本最多 200 行、4000 字。截断时提示还有多少没列出、没显示。
  - **接口**：`service.SnapshotFileSummary(gameID, snapshotID, name)`（`internal/service/filetext.go`）只读，返回 `{format, root, note}`；原来的 `SnapshotFileText` 保留，仍按 256 KB、1200 字读原始文字。两者共用 `archive.ReadFileHead` 读文件开头。前端绑定生成到 `views/bindings/.../internal/summary/`，`views/src/api.ts` 导出 `SnapshotFileSummary`、`SummaryNode`、`formatLabel`，以及主界面和弹窗共用的 `FileView`/`emptyFileView`。
  - **前端组件**：`FileViewPanel.vue`（加载/出错/摘要/认不出时提示并可点「看原始文字」，主界面文件行和「单独恢复」弹窗共用）、`SaveSummary.vue`（格式名、类名、项数、说明和树）、`SummaryNode.vue`（递归折叠节点）。`GameDetail.vue` 负责文件行与就地展开，`FileRestoreDialog.vue` 的下半部分显示选中文件的摘要。
  - 顺手修了一个摘要的显示 bug：弹窗里选中文件后，`App.vue` 的 `onPickFile` 改的是赋给 `ref` 的原始对象，绕过了响应式代理，界面会一直停在「正在整理…」，要等别的状态变化（比如 3 秒的运行轮询）才刷新。现在改为直接改 `fileView.value` 这个响应式代理。
  - **验证情况**：`go test ./internal/...`、`go vet . ./internal/...`、`GOOS=darwin go vet -tags purego . ./internal/...`、`views/` 里 `npx vue-tsc --noEmit`、`wails3 build` 都通过，`bin/save-hub.exe` 已重建。在隔离的临时目录里用真实存档库副本（53 款游戏）统计过格式分布：.NET 14 个（Ntraholic、觅长生那些文件都读到结尾、没有不完整提示）、JSON 246 个（含 3 个读一半带提示的）、INI 35 个、纯文本约 500 个，其余约 4800 个认不出、414 个空文件、177 个只有空白；`GameData1.sav`（整篇 base64）在加上编码判定后归为认不出。用临时的无界面浏览器预览（替换前端传输层为真实 Go 侧样本，用完即删，不入库）截图核对了 Ntraholic 和觅长生的 .NET 树、JSON 读一半提示、配置文件小节、认不出格式的文件、深色主题、窄窗口，以及「单独恢复」弹窗里的文件清单和摘要。`internal/summary/real_test.go` 是 opt-in 测试：`SAVEHUB_REAL_SUMMARY=<存档目录> go test ./internal/summary -run RealFiles -v`，只打印不做断言。
  - **已知限制**：不认 zip、加密或压缩过的数据、SQLite 等其他二进制格式；只读不写，不按游戏做语义解析；很大的结构（超过 16 MB 或超过树的上限）会被截断并在界面上说明不完整；整篇编码数据的判定是启发式的，极少数边界文件可能被归到认不出（点「看原始文字」照样能看）。
- 2026-12-27：摘要再精简一层：默认只看「概况」。
  - **是什么**：文件行和留底弹窗里的摘要，默认只列最多 6 项像进度的字段（`名字 值`；列表/对象只给 `名字 N 项`），底下写「还有 N 个字段」和「按字段名挑的，未必准」，点「全部内容」才展开之前那棵完整的折叠树（再点「收起」回去）。纯文本默认只给开头 5 行，同样能点「全部内容」看之前的 200 行。认不出格式还是原来的「看原始文字」。
  - **怎么挑**（`internal/summary/brief.go`，只看字段名，不针对游戏）：按词根分档——进度（progress/completion/percent/进度）、章节关卡与等级（chapter/stage/phase/level/lv/rank/章节/关卡/等级…）、资源分数（money/gold/coin/score/point/金币/积分…）、时间（day/playtime/date/year/time/天数/时长/日期…）、任务剧情（quest/task/story/stories/clear/unlock/任务/剧情/通关/解锁/成就…）、其他属性（exp/stamina/energy/hp/skill/经验/体力/技能…）。非零值排在零值前面，同档按字段原来的顺序，最多 6 项。英文按 camelCase、下划线、数字交界拆词，中文按包含。
  - **不挑什么**：名字含 id/guid/uuid/hash/ticks/version/ver/seed/index/idx/slot/key/token/checksum/crc/jsonobject 的；以数字下标收尾的（`...level.0` 这种数组元素、扁平路径）；值是 GUID、很长的哈希/base64（≥24 个编码字符）或 12 位以上纯数字（ticks、时间戳）的；空值、超过 40 字的；`_JSONObject` 这种下划线开头的尾段。小数在概况里修到最多两位（完整值看全部内容）。带点的扁平字段名在概况里只显示最后一段，缩完撞名就保留全名。
  - **顶层特别大的 JSON**：展示树照旧只留前 60 个顶层字段防太大，但挑概况时用 `jsonFields` 单独扫一遍全部顶层字段。原因是觅长生 `Avatar0_0.sav` 顶层有 5300 多个扁平字段（`Avatar0_0.configEquipSkill0.level.0` 这种），只看前 60 个会被带下标的 level 噪音占满，真正的 `level`、`money` 排在后面全漏掉。本机实测：Ntraholic 主存档概况是 progress / levels / alice_level / ex_level / money / days；觅长生 `Avatar0_0` 是 WuDaoZhiLevel / level / money / nowTime / NextCreateTime / lastYear，`AvatarInfo` 系列是 avatarLevel / gameTime。
  - **接口与组件**：`summary.Result` 和 `service.SnapshotFileSummary` 增加 `Brief`（`Brief{Name,Kind,Value,Count}`）和 `Hidden`（没进概况的顶层字段数），绑定已重新生成；前端 `SaveSummary.vue` 默认显示概况，`showAll` 切换全部内容并随文件切换自动重置，样式加了 `.summary-foot`。纯文本的概况在前端按行截前 5 行。
  - **已知限制**：这是按字段名猜的，可能挑错或挑不出（界面写「没挑出像进度的字段。」）；藏在嵌套对象里的进度不会进概况（比如 Dark Land 存档的 DayCount 在 `[SaveData][SaveDataInfo]` 里），要点全部内容自己找；顶层是列表时没有字段名可挑。用户的意思是这一版先看效果，不够用就到此打住，后续考虑给 agent 接原始内容让 AI 分析。
  - **验证**：`internal/summary` 加了 brief 的测试（含顶层字段超过 60 个的场景），`go test ./internal/...`、`go vet . ./internal/...`、`GOOS=darwin go vet -tags purego . ./internal/...`、`views/` 里 `npx vue-tsc --noEmit`、`wails3 build` 都通过；用临时组件预览截图核对过默认概况、纯文本前 5 行、挑不出时的提示和展开后的全部内容（预览文件已删）；`bin\save-hub.exe` 和 `bin\fix\save-hub.exe` 已重建（内容相同）。
- 2026-12-27：内置 AI 解读，并把文件列表按「游戏里的存档位」整理。
  - **存档位识别**（新包 `internal/saves`）：先滤掉配置、日志、缓存、分析数据等噪音（`Config`、`Logs`、`Crashes`、`Analytics`、`*cache*`、`CollectedPSOs`、`Gamelet`、`KillCams`、`sdklogs`、`sdkdata`、`Download/Upload` 这类目录；`.log/.txt/.vdf/.html/.png/.jpg/.mp4/...` 这类扩展名；名字里带 config、setting、prefs、option、cache、cfg、hosts、cookies 等的文件），剩下的再判断像不像存档（存档常用扩展名 `.sav/.save/.dat/.data/.sl2/.es3/.nvlsav/...`、名字带 save/slot/存档、无扩展名、未知扩展名如 `.dontdeletethisdata`、存档目录里的 json/ini/xml/bin）。分组规则：`<前缀><存档号>_<子号>` 同存档号的文件合为一个存档位（觅长生 16 个文件 → 1 个存档位，主文件优先 info/save/player 之类）；同名不同扩展名合为一组；纯数字或末尾带编号的文件各成一个存档位（0.sav、ntraholic2_1_27…、GameSave_0、auto-1-LT1）；其余同目录、同一秒改动、同为自动/手动的归一组（savedata.ini + inventory.sav）。标签形如「存档 27」「自动存档 1」，撞名回退主文件名。
  - **真实目录实测**：Ntraholic 6 个文件 → 6 个存档位；觅长生 70 个文件 → 4 个角色存档位（各 16 个文件）+ `TuJianSave`，`output_log.txt`、`steam_autocloud.vdf`、html、Unity 分析数据等 5 个进「其他文件」；Wandering Sword 67 个文件 → 45 个 `.sav` 存档位 + 22 个其他文件（`Config/`、`Logs/`、`JHSaveConfig.sav`、`steam_autocloud.vdf` 等不再当存档）。注意 Wandering Sword 的 30–59 号 `.sav` 目前也会列出，没有区分它们是不是自动存档；Atelier 的 `autosave.ini` 与 `inventory_auto.sav` 因时间差超过 1 秒被分成两个自动存档，后续可按需要再调。
  - **摘要支持压缩和 UE 存档**（`internal/summary/gvas.go`）：`Parse` 新增 `FormatGVAS`（`gvas`）。文件前面的 12 字节小头 + zlib 流（也支持 gzip）会先解开；GVAS 读文件头、类名和顶层属性。实测 UE4.26 SaveGame 的属性 tag 在类型信息后面都有一个固定字节，再跟 `size` 字节数据；数组数据以 int32 项数开头，Map/Set 数据开头常见一个 0 再跟真正的数量；DateTime 是 8 字节 ticks，Vector 是 3 个 float，大块 Byte 数组（缩略图）跳过。逸剑风云决 `15.sav` 能读出 `MapName=LV_25_P`、`SaveGameTime=1362`、`Money=500000`、`Quests=20 项`、`DifficultyMode=EDifficultyMode::Hell` 等。概况词根补了 map/scene/location/area/zone/place。
  - **内置 AI 解读**：`config.Settings` 新增 `AI`（`baseUrl`、`apiKey`、`model`，默认 `https://api.deepseek.com/v1` + `deepseek-chat`，任何 OpenAI 兼容的 `/chat/completions` 都能用）；`SettingsView` 增加 aiBaseUrl/aiApiKey/aiModel，`SetAISettings` 保存并校验地址。`internal/service/ai.go`：`SnapshotSaves` 返回存档位 + 其他文件 + 已缓存的解读；`AnalyzeSlot` 只取这个存档位的文件，用现有 `summary` 生成给 AI 的内容（优先主文件、整个提示约 6 万字上限），调用模型，解析成 `AIProgress{title, summary, items[{label,value,source}], confidence, notes, model, time}`；按快照把结果缓存到 `<数据目录>/ai/<游戏ID>/<快照ID>.json`（按存档位 key），失败不缓存。API Key 只保存在本机 `settings.json`；点击解读时会把当前存档位整理出的内容发给所配接口。
  - **前端**：GameDetail 的当前备份按存档位卡片显示（存档名、修改时间、文件数、大小；AI 结果贴在卡片里：标题、几条 `label value`、一句概括、解读时间和把握程度）；按钮有「AI 解读 / 重新解读」「恢复」（恢复该存档位的全部文件，走 `RestoreFiles`，照旧先留底、拦运行、失败回滚）和整排的「AI 解读全部」；原来的逐文件列表收进「按文件查看」，配置/日志等收进「其他文件」。「按文件查看」和「其他文件」都默认折叠。SettingsDialog 新增「AI」页；`api.ts` 增加 `SaveLayoutState`、相关类型和 `gvas` 格式名。
  - **已知边界**：AI 只会依据给的摘要内容判断，可能猜错或看不出，靠 title/items/notes/confidence 给用户核对；一次发送摘要（没有只读工具循环），内容被截断（6 万字/单文件预算）时可能漏掉关键字段；有的游戏目录里没有真正的存档文件（只有配置/日志等），会显示「没有找到像游戏存档的文件」。
  - **验证**：`go test ./internal/...`（`internal/saves`、`internal/summary` 的 GVAS/压缩测试、`internal/service` 用 httptest 假模型服务验证请求、错误和缓存）、`go vet`、Mac vet、`vue-tsc`、`wails3 build` 都通过；拿本机真实快照只读生成过提示词核对内容；用临时组件预览截图核对过存档位卡片和 AI 卡片的显示。没有调用过真实模型（未配置 key）。
- 2026-12-27：修了 TheCensorer 存档目录认错（用户反馈：同步后只有日志/分析数据，列不出任何存档）。
  - **原因**：TheCensorer 的真实存档在安装目录下 `Records\1..10\`（每个存档位一个数字文件夹，里面有 `Record.dat`、`RecordTitle.dat`、`ScreenShot.png`），设置是 `Records\UserSettings\UserSetting.dat`；`AppData\LocalLow\TheBigSStudio\TheCensorer` 只有 `Player.log`、`Player-prev.log` 和 Unity 分析数据。嗅探只认了 LocalLow；而且 TheCensorer 的安装目录是靠目录名猜的（卸载注册表和 Steam 清单都没有），`scan.Scan` 时安装目录还是空的，所以判断挪目录的时机太早。
  - **改法**：`internal/scan` 新增 `LocateInInstall`：候选目录里没有任何像存档的文件（`saves.Analyze` 一个存档位都没有）时，去安装目录下一层找 `Saves`、`SaveData`、`SaveGames`、`Records`、名字含 save/record 的文件夹，确认里面有存档位就把路径换过去，并用 `MovedFrom` 记下旧路径。`Service.Refresh` 现在先按名字给候选补安装目录（`guessInstallDirFull`，`_Data` 目录退一级），再调 `LocateInInstall`。`absorbCandidate` 在 Refresh 时认领旧的自动条目、把路径改过来（手动条目不动；旧路径在忽略名单里就不会复活；`MovedFrom` 也查忽略名单）。
  - **存档位**：`internal/saves` 新增「数字命名的存档文件夹」规则：`Records/1/Record.dat` + `Records/1/RecordTitle.dat` 归为「存档 1」，`ScreenShot.png` 进其他；`UserSettings` 因为名字含 setting 被当设置滤掉。TheCensorer 现在有 10 个存档位（1–10，5–10 是空存档位，只有 0 字节的 RecordTitle.dat）+ 5 个其他文件（4 张截图 + 用户设置）。`Record.dat`、`RecordTitle.dat` 都是 JSON，AI 能读 `Stage`、`GameSeconds`、`Scene` 等字段。
  - **实测**：在 `bin\data` 的临时副本上跑 `Refresh`：TheCensorer 的路径从 `AppData\LocalLow\TheBigSStudio\TheCensorer` 换成 `I:\Hgame\[PC]审查员\Records`，`SyncBackup` 后 `SnapshotSaves` 返回 10 个存档位；原有旧快照（8 个日志文件）保留，新同步后进留底。真实库没动，需要用户点「重新嗅探」再点「同步存档」。
  - **测试/验证**：`internal/scan` 新增用例（安装目录存档替换纯日志目录、已有真存档不被替换、安装目录没有存档不认）；`internal/service` 新增认领旧自动条目、忽略名单、手动条目不动；`internal/saves` 新增数字文件夹归组。`go test ./internal/...`、`go vet`、Mac vet、`vue-tsc`、`wails3 build` 都通过；`bin\save-hub.exe` 16:14 重建；`bin\fix\save-hub.exe` 当时正被用户运行，先把旧文件改名为 `bin\fix\save-hub-old.exe`（进程结束后可删）再放上新版。
- 2026-12-27：存档数量要「真实」：过滤空占位、识别自动存档环形缓冲，手动/自动分开显示（用户反馈 TheCensorer 只存了 4 个却显示 10 个、逸剑风云决只有 30 个存档位却把 45 个全读出来了）。
  - **TheCensorer 10 → 4**：`Records\5..10` 里只有 0 字节的 `RecordTitle.dat`，是没用到的空占位。`internal/saves` 现在**完全忽略 0 字节文件**（既不算存档位也不进「其他文件」，避免占位噪音）；前端「按文件查看」仍能看到/单独恢复它们。真实目录实测：4 个存档位（1–4）+ 5 个其他文件。注意不能改成「小于 N 字节」：觅长生的 `SaveAvatar0_0.sav`（1 字节）、`GameVersion`（2 字节）、`IsComplete`（4 字节）都是合法存档，靠 `patternA` 并进角色存档位；子代理审计了本机 53 款游戏，没有真实存档是 0 字节的，过滤是安全的。
  - **逸剑风云决 45 → 15 手动 + 30 自动**：0–29 号是 30 个手动存档位（本机用了 15 个：0,1,3,4,5,6,7,8,9,10,12,15,27,28,29）；30–59 号是游戏的自动存档环形缓冲（30 个都存在）。证据：`Wandering_Sword.log` 有 `LogTemp: Current AutoSaveIndex: 50`；30..59 的修改时间按 50→59→30→49 回卷一圈；Steam 讨论和 Nexus 的 QuickSave mod 也都说 0–29 手动、30–59 自动；`JHSaveConfig.sav` 的 `SaveGameList` 60 项只有地图/时间/缩略图，没有手动/自动标记。**通用规则** `markAutoRings`（不针对这款游戏）：同目录、同前缀、同扩展名的编号单文件存档位，按编号排成连续区间，按修改时间旧→新排序后，若某个**末尾子区间**（≥ `autoRingMin=10` 个）的编号顺序正好是该区间的循环旋转（发生过回卷）就标为自动存档（`Slot.Auto=true`，标签「自动存档 N」）。先找最长回卷后缀是因为手动 27–29 与自动 30–59 编号相连；只连续不回卷不算自动（玩家也可能连着存几格）。已知边界：还没回卷过的新自动存档环认不出来；自动存档名字本身带 auto 的仍按名字识别。
  - **前端手动/自动分开**：新增 `views/src/components/SaveSlotCard.vue`（存档位卡片，带「AI 解读/重新解读」「恢复」，AI 结果贴在卡片里）。`GameDetail.vue` 主列表只列手动存档位；自动存档单独放在默认折叠的「自动存档（N 个）」里，并注明「游戏自动轮换保存的，不算手动存档位」，每个自动存档也能单独解读/恢复。顶部标题行显示 `识别出 X 个存档位 · 另有 Y 个自动存档`；「AI 解读全部」只解读手动存档位；只有自动存档时主标题显示自动存档数量。`currentSummary` 同理。
  - **审计发现的其它已知边界**（不在本次用户点名范围，未改）：Atelier 的 `autosave.ini` 与 `inventory_auto.sav` 因修改时间差 18 秒被拆成两个自动存档；Dark Land 的 `SaveFile.es3` 只有音量设置却被当存档位；RDR2 的 `PRDR*` 是拍照 JPEG 容器被当 20 个存档位；GTA V 的 `cloudsavedata.dat` 被算第二个存档位；Marvel、UAGame（`.json.TXDownloadTask` 下载任务）、雀魂 Cookies/Library 等还有元数据被当存档的误报。后续可按同类「内容/命名」规则继续收。
  - **验证**：真实目录只读重跑 `internal/saves`：TheCensorer `files=19 manual=4 auto=0 other=5`；逸剑风云决 `files=48 manual=15 auto=30 other=3`（其他 = `JHSaveConfig.sav`、`JHGameConfig.cfg`、`steam_autocloud.vdf`）；子代理用 53 款真实路径复核，除逸剑风云决外没有其它游戏的 `Auto` 数变化，环形识别没有误伤。`internal/saves` 新增 `TestNumberedSlotDirectories`（含 0 字节空占位）、`TestNumberedSaveRingBecomesAuto`（手工位 27–29 与自动环 30–59 相邻）、`TestConsecutiveWithoutWrapIsNotAuto`。`go test ./internal/...`、`go vet`、Mac vet、`vue-tsc`、`wails3 build` 全部通过；`bin\save-hub.exe` 16:41 重建（13,191,168 字节，SHA256 `EAE1473F…`），`bin\fix\save-hub.exe` 同步为同一份，失效的 `bin\fix\save-hub-old.exe` 已删。
- 2026-12-27：修千恋万花（SenrenBanka）存档位只读出 2 个；收拾「展开后收不回去」的折叠交互。
  - **原因**：`AppData\Roaming\YuzuSoft\SenrenBanka` 里只有 `data_anchor.ksd`（引擎锚点）、`savecheck`、`senrenbanka.cfu`（配置），之前 `.cfu` 和 `data_anchor.ksd` 被当成存档，误报 2 个；真正能读档的 8 格手动存档在 Steam 云存档缓存 `E:\steam\userdata\<账号>\1144400\remote` 里，每格是 `data_0001_01.bmp` … `data_0001_08.bmp`，即 **BMP 缩略图后面接了一段 KSD 存档数据**（BMP 像素数据在偏移 415206 结束，后面是 `FE FE 02 FF` KSD 头 + zlib 流，解开是 UTF-16 的 TJS 文本）。`data_quick_01.bmp` 是快速存档、`data_continue.bmp` 是继续存档；`datasu.ksd`（CG 解锁等全局数据）、`datasc.ksd`（设置/书签）、`savecheck` 都不是存档位。截图里游戏的 12 格是上限，实际用了 8 格。
  - **Steam 云存档**（新文件 `internal/scan/steamcloud.go`）：`attachSteamCloud` 在 `Scan` 里 `attachSteam` 之后执行；候选目录没有存档（`hasSaves` 为假）而 `userdata\<账号>\<AppID>\remote` 里有存档时，把路径换到 remote 并记 `MovedFrom`，由 `Refresh` 的 `absorbCandidate` 认领旧条目。同一 AppID 有多个账号时取文件修改时间最新的 remote。已有真实存档的候选不会被换走。本机顺带让 `JUMP_FORCE` 从 `AppData\Local\JUMP_FORCE\Saved`（只有配置/日志）换到 `E:\steam\userdata\<账号>\816020\remote`（`JFSaveData.dat`）。`saveInputs`（`internal/service/ai.go`）给快照文件清单补上 `Embedded`。
  - **附带存档数据的图片**（新文件 `internal/saves/embedded.go`）：`saves.File` 新增 `Embedded`；`saves.HasEmbeddedData(path)` 支持未压缩 BMP（按头算像素结尾）和 PNG（走到 IEND），图片内容之后多出 ≥256 字节就认为附带存档数据；`Analyze` 里这类文件不受图片扩展名噪音影响，**一张图片就是一个存档位**（不按 `_编号` 合并），文件名里的 `quick`/`continue` 归自动存档。调用方：`scan.collectSaveFiles`、`service.saveInputs`。`HasEmbeddedData` 不解析图像内容。
  - **噪音补充**：`saves` 把 `.cfu` 从存档扩展名挪到配置扩展名；`noiseWords` 增加 `data_anchor`、`datasu`、`datasc`（柚子社/KiriKiri 的锚点、全局解锁和设置文件）。自动存档命名识别改为按词判断（`autoName`/`nameWords`）：支持下划线、括号、camelCase、字母数字交界，`[SAVE]AUTO`、`saveAuto`、`data_continue`、`QuickSave` 都能认；`continue` 只在单独成词或以它收尾时才算自动存档，`ContinueStory` 不算。
  - **实测**：`internal/saves` 只读扫真实 remote：`files=13 manual=8 [存档 01..存档 08] auto=2 [自动存档 01 自动存档] other=3 [datasc.ksd datasu.ksd savecheck]`；旧的 AppData 目录 `manual=0 other=3`；`JUMP_FORCE` remote `manual=1 [JFSaveData]`。`SAVEHUB_REAL_SCAN=1` 真扫现在给出 `SenrenBanka` 和 `JUMP_FORCE` 的路径都在 Steam userdata remote。在 `bin\fix\data` 的临时副本上跑 `Refresh` + `SyncBackup`：千恋万花路径从 AppData 换到 remote、游戏 ID 不变，旧快照（3 个文件）变留底，新快照 `files=13 manual=8 auto=2 other=3`。
  - **前端折叠按钮**：新增 `views/src/components/CollapsePanel.vue`，`GameDetail.vue` 的「自动存档」「其他文件」「按文件查看」原来的原生 `<details>` 换成它：标题旁有明确的「展开/收起」按钮，展开后底部还有一个「收起」按钮，长列表不用滚回顶部。`style.css` 对应的 `details/summary` 样式换成 `.collapse-*` 样式。
  - **已知限制**：KSD/TJS 内部字段还没接进 `internal/summary`，所以千恋万花这些 BMP+KSD 存档位的「摘要」和 AI 解读暂时读不出 `playTime`、章节等字段（会显示认不出格式）；后面可以补 KSD 解开 + TJS 字面量解析，并把对话历史这类大块内容裁掉再给 AI。`internal/saves` 的其它审计发现（Atelier 自动存档拆成两个、Dark Land 的 sidecar 没配对、RDR2 的 PRDR 照片、UAGame 的下载任务等）这轮没有处理。
  - **验证**：`go test ./internal/...`（新增 `TestHasEmbeddedDataOnBMP`、`TestEmbeddedImagesBecomeSlots`、`TestAutoNameWords`、`TestSteamCloudReplacesConfigOnlyDir`、`TestSteamCloudDoesNotOverrideRealSaves`）、`go vet`、Mac vet、`vue-tsc`、`wails3 build` 都通过；`bin\save-hub.exe` 17:23 重建（13,207,552 字节，SHA256 `CB7C78645133…`），`bin\fix\save-hub.exe` 同步为同一份。这轮没来得及在真实窗口里点界面核对折叠按钮（CUA 授权超时），前端只做了类型检查和构建。
- 2026-12-27：AI 解读可收起；补齐千恋万花 KSD/TJS 内容解析、RPG Maker 系列识别与存档处理、审计误报清理、网游/含联机单独分类。
  - **AI 解读收起**（`views/src/components/SaveSlotCard.vue`）：每个存档位的 AI 解读卡片可以单独收起；有解读时操作区多一个「收起解读 / 展开解读」按钮（收起只隐藏结果，结果还留着），点「重新解读」会重新展开。上轮加的「自动存档 / 其他文件 / 按文件查看」折叠面板保持不变（那是另一处）。
  - **KSD/TJS 摘要解析**（新文件 `internal/summary/ksd.go`，由子代理 `ksd-parser` 实现）：`summary.Parse` 新增 `FormatKSD = "ksd"`，能识别独立的 KSD（`FE FE 02 FF` 开头）、BMP 尾部附带 KSD、PNG 尾部附带 KSD；KSD 在魔数后前 64 字节找 zlib 流（限 64MB），按 UTF-16LE/UTF-8 解码 TJS 字面量并解析（`(const) %[...]` 字典、`(const) [...]` 数组、字符串转义、整数/小数/十六进制浮点、`void/true/false`、注释、尾逗号）。解析器有节点/深度/子项上限，未知语法保留已读部分并加 Note。KSD 存档会整理成顶层 `chapter → playTime → storeTime → savedAt → lastText → currentChartPos → scene → user → id → core → history`；`renderMsg/historyData/foreMessageLayers/...` 与 `scenePlayer.histories` 等对话历史只留条数，不淹没 AI 大纲；Brief 手工取 6 项。实测 `data_0001_01.bmp`：chapter 4-2、playTime 1857000、storeTime 1700992859000、savedAt 2023-11-26 18:00:59、lastText「尽管如此…」；`data_0001_08.bmp`：chapter 8-5、savedAt 2023-12-30 05:15:33。`internal/service/ai.go` 的 `aiFormatName` 增加 KSD/TJS 文案，前端 `api.ts` 的 `formatLabel` 增加 `ksd: 'KSD/TJS 存档'`。摘要最多读文件头 16MB；KSD 真实文件不大，没影响。
  - **RPG Maker 系列**：之前完全嗅不到（库内 0 款），因为 MV/MZ 存档在安装目录的 `www\save` / `save`，非 Steam 安装目录不在嗅探根里。现在 `scan.ScanWithGuesses`（`Refresh` 先 `GuessDirs` 再调用）会在 Steam 清单的安装目录和 `GuessDirs` 的目录里找引擎特征：MV/MZ 看 `package.json` 的 `main`（`www/index.html` → `www\save`、`index.html` → `save`、`data\www\index.html` → `data\www\save`）以及 `js/rpg_core.js` / `js/rmmz_core.js`；老引擎看 `Game.ini` 里的 RGSS + `SaveN.rxdata/rvdata/rvdata2`，2000/2003 看 `RPG_RT.ini/exe` + `SaveN.lsd`；只有存在真实 `fileN/SaveN` 存档才产生候选（只有 config/global/common 不算）。候选 `Kind="rpgmaker"`、带安装目录/SteamAppID/InstallExes；`GameDetail` 的引擎名增加「RPG Maker」。`GuessDirs` 里含备份/下载标记的路径跳过，避免把 `I:\游戏备份`、`D:\BaiduNetdiskDownload` 等副本也收进库；`guessDirs` 在 `Service` 里做成可替换字段，服务测试默认返回空，避免测试受真机目录影响。真实机实测找到 8 款已安装 RPG Maker：Detective Girl of the Steam City（MV，11 手动档）、Miss Lisette's Assassin Maid（MV，3）、Princess Project（MV，5）、Winter Memories（MV，6）、Tunnel Escape Demo（MZ，1 手动）、PleaseSubscribe（MV，2）、一次性交易大师（MV，4）、绯月仙行录v1.289（MZ，5 手动 + 1 自动 `file0`）。`ScanWithGuesses` 真机约 1 秒（`GuessDirs` 2774 个目录）。
  - **RPG Maker 存档位规则**（`internal/saves`）：`fileN.rpgsave` / `fileN.rmmzsave` 每文件一格，标签「存档 N」；MZ 的 `file0.rmmzsave`（以及 MV 插件可能出现的 `file0.rpgsave`）是 `Auto=true`「自动存档 0」；`SaveN.rxdata/rvdata/rvdata2/lsd` 每文件一格。非 `fileN` 的 `.rpgsave/.rmmzsave`（global/config/common/cgmz/persistent/GlobalData 等）不是存档位；`.rvdata2/.rvdata/.rxdata/.lsd/.rgss3a/...` 只有 `SaveN.*` 才算存档，`Data/*.rvdata2`、`Game.rgss3a` 进其他。RPG Maker 档位不参与 `markAutoRings`（修掉 12 个连续手动档在回卷 mtime 时全被标成自动存档的隐患）。真实 8 个目录档位数全部核对正确。**恢复语义注意**：按单档恢复目前只放回 `fileN/SaveN`，不会同时回滚 `global.rpgsave/global.rmmzsave`（避免把其它档位的读档索引改旧）；如果恢复的是已经删掉、读档菜单里不存在的档，可能需要用「全部恢复」整套回退。
  - **网游/含联机分类**（新包 `internal/gamemode`）：保守的已知名单 + AppID 优先，然后按规范化后完全相等的游戏名、exe 名、安装目录名、存档目录名匹配，不做子串猜测。纯网游 `online`：Naraka/永劫无间（1203220）、Mecha BREAK/解限机（2452280）、Marvel Rivals/漫威争锋（2767030，本机名为 Marvel）、Arena Breakout: Infinite/暗区突围（2073620，本机 UAGame）、Calabiyau/Strinova/卡拉彼丘（1282270）、雀魂麻將（1329410）、Endfield/终末地（4732690）、NIKKE/勝利女神：妮姬（无 AppID）。单机带在线 `hybrid`：GTA V（271590）、RDR2（1174180）、JUMP FORCE（816020）、Vindictus/洛奇英雄传：反抗命运。判定不靠反作弊/WebView/mmkv 等特征（单机也有），没命中就按普通单机。`GameView` 新增 `playMode`（`online`/`hybrid`/空，不改 `library.json`，刷新即时生效）。前端：左侧分类筛选新增内置「网游（N）」「单机（N）」「含联机（N）」（「全部类别」仍然显示全部，不默认隐藏）；分类树在用户分类前面多一个内置「网游」组，未分类计数/未分类组排除纯网游；列表行和详情标题加「网游」/「含联机」badge；纯网游详情页不按存档位统计，改为横幅说明本地只有设置/缓存，原始文件仍可在「按文件查看」看到，「同步存档」仍可用于备份本地文件；含联机游戏照常管理单机存档。真实库分类结果：9 条纯网游（Calabiyau、Endfield、Marvel、Mecha BREAK、Naraka、UAGame、勝利女神：妮姬×2、雀魂麻將），4 条含联机（GTA V、RDR2、JUMP_FORCE、Vindictus）。
  - **误报清理**：`saves` 新增/调整：Atelier 的 `autosave.ini` + `inventory_auto.sav` 没编号自动存档按同目录合成一个（3→2，1 手动 + 1 自动）；Dark Land `[SAVE]<uuid>/[SAVE]AUTO` 与同秒 `External Save Data_N` 配对（12→3：2 手动 + 1 自动），没有主存档的孤儿 sidecar 进其他，`[SAVE]uuid` 标签取前 8 位；`SaveFile.es3` 若顶层全是音量/画质/语言等设置字段（新 `IsConfigOnly`，由 `scan`/`service.saveInputs` 探测）不算存档；Rockstar Profiles 下的 `Player`（同目录有 `cloudsavedata.dat` 时）和 `PRDR*` 照片、`cloudsavedata.dat` 不是存档（RDR2 23→0，GTA V 2→1 `SGTA50015`）；UAGame `*.TXDownloadTask` 下载任务排除（16→0）；`.cfu`/`data_anchor`/`datasu`/`datasc`/`mmkv`/`persist`/`prdr`/`cloudsavedata`/`library`/`volume`/`afinfo`/`commonSystemData` 等噪音补充；`system` 精确名不作存档；雀魂（2→0）、NIKKE 两条（各→0）、Endfield（1→0）、AliceSoft（2→0）、HolyKnightRicca（2→1，`costume.sav` 算外观解锁进其他）、motherfucker-steam（`persistent` 进其他，1 手动 + 10 自动）。仍存疑：`葬花` 的 `SaveMessage.es3`（加密，未确认是否只是消息记录）暂按存档位显示，实际 2 个（SaveMessage + 自动存档）；Calabiyau 本地 3 个、Marvel 本地 7 个误报在「网游」详情页不按存档位展示，但 `SnapshotSaves` 底层仍会列出这些名字。
  - **验证**：`go test ./internal/...`（新增 `internal/gamemode` 测试、`internal/summary/ksd_test.go`、`internal/saves` 的 RPG Maker/Atelier/Dark Land/RDR2/costume/IsConfigOnly 等测试、`internal/scan/rpgmaker_test.go`）、`go vet`、Mac vet、`vue-tsc`、`wails3 build` 全部通过；`bin\save-hub.exe` 17:51 重建（13,333,504 字节，SHA256 `A968E3CB812BD68E856497AA83F5DA670D7DDB2E6C9C1680BB16FBE5811C61B7`）。真实扫描验证 8 款 RPG Maker；在 `bin\fix\data` 的临时副本上跑 `Refresh`：`added=8`，Detective Girl 同步后 `manual=11 auto=0 other=3`；`ListGames` 模式统计 `online=9 hybrid=4`。当前用户还在运行旧版 `bin\fix\save-hub.exe`（17:28 启动），所以先把旧文件改名成 `bin\fix\save-hub-old.exe` 再放新版；关掉旧窗口后可以删掉它。没有对前端新界面做真实窗口截图核对（CUA 授权此前超时），前端只做了类型检查和构建。
- 2026-12-27：修 RPG Maker 图标和存档内容解析；把「网游 / 含联机 / 纯单机」做成三种长期内置的基础分类。
  - **RPG Maker 图标**：原因是 MV 的 `Game.exe` 是通用 NW.js 外壳，图标是 RPG Maker 自带的骑士/城堡默认图标；多款 MV 的 `www/icon/icon.png` 也是同一张默认图标（SHA256 `E1875CDC887D…`）。新文件 `internal/icon/rpgmaker.go`：`RPGMakerIconPath` 读 `package.json` 的 `window.icon`（支持根目录、`data/`、`www/`）；`IsStockRPGMakerIcon` 识别 MV 默认骑士图；`SteamIconPath` 从 `appcache\librarycache\<appid>\` 里找没有固定名字的小 jpg（跳过 header/library/logo/hero 大图，也支持旧版 `<appid>_icon.jpg`）；`SaveImageToPNG` 把 PNG/JPG 转存为 `icons\<id>.png`。`Service.extractIcons` 对 `Kind=="rpgmaker"` 每次刷新强制重取（覆盖之前的错误缓存），顺序：自己换过的 `window.icon` → Steam 商店缓存小图标 → 安装目录 exe 图标（如一次性交易大师的启动器）→ 默认 `icon.png` 兜底；其它游戏维持原逻辑。实测 Detective Girl / Miss Lisette / Princess Project / Winter Memories 用 Steam 缓存图标，Tunnel Escape Demo / 绯月仙行录用游戏自定义 `icon.png`，一次性交易大师用根目录 exe 的像素图标；PleaseSubscribe 本地只有默认 icon.png 且无 Steam，仍是默认图标（没有别的来源）。`internal/icon/rpgmaker_test.go` 覆盖图标查找、Steam 缓存筛选、图片转 PNG。
  - **RPG Maker 存档内容解析**（新文件 `internal/summary/rpgmaker.go`）：`FormatRPGMaker = "rpgmaker"`，`Parse` 在 JSON/KSD 之后、NRBF 之前调用。MV 的 `.rpgsave` 是 Base64 的 LZString（按 lz-string 1.x 的 `decompressFromBase64` 实现）；MZ 的 `.rmmzsave` 是 JSON → zlib → 每个字节当作 Latin-1 字符再按 UTF-8 写盘（还兼容原始 zlib/gzip 字节和 `78 01` 的 pako 结果）。解出后必须是 JSON 对象/数组才认，普通 Base64 不会误判。概况单独从常见结构取：`system._framesOnSave` 按 60fps 换成时:分:秒 → `playTime`、`actors._data` 的 `_name`/`_level` → `actors`（如「贝娅特丽丝 Lv4」）、`party._gold` → `gold`、`map._mapId` → `map`、`system._battleCount/_winCount` → `battles`；「全部内容」仍是原 JSON 树。实测 Detective Girl `file2.rpgsave`：playTime 2:08:30、gold 32143、map 213、battles 11 场（胜 11）；Tunnel Escape Demo `file1.rmmzsave`：08:17、贝娅特丽丝 Lv4、172、map 3、5 场（胜 4）；绯月仙行录 `file1.rmmzsave`：1:23:15、上官月 Lv28 等、9800、map 12、16 场（胜 15）。`global.rpgsave`/`config.rpgsave` 也能解开看到 JSON（但在存档位列表里仍属于其他文件）。`internal/service/ai.go` 的 `aiFormatName` 和前端 `api.ts` 的 `formatLabel` 增加 `rpgmaker`；`internal/summary/rpgmaker_test.go` 用真实 MV `config.rpgsave` Base64 样本和合成的 MZ 数据测试。
  - **三种基础分类**：`playMode` 仍由 `internal/gamemode` 实时判定；没列入名单的按「纯单机」。这三种（**网游 / 含联机 / 纯单机**）是内置、长期固定的基础分类，不写进 `library.json` 的玩家自定义分类，也不显示在「管理分类」里（用户不能改名/删除）；左侧分类筛选永远列出：全部分类、网游、含联机、纯单机、未分类、玩家自定义分类；分类树顶部固定是这三个基础分类组，再下面是玩家自定义分类组和「未分类」组。每个游戏恰好属于一个基础分类；「未分类」现在只表示没挂任何**自定义**分类（不再排除网游）。左侧搜索也匹配「网游 / 含联机 / 纯单机」。列表行只给网游加小标签（含联机和纯单机不额外贴，避免满屏），详情标题三种都会显示 badge；纯网游详情仍不按存档位统计。RDR2、GTA V、JUMP_FORCE、Vindictus 都在「含联机」，不混进网游。
  - **AI 卡片布局**（2026-12-27 18:08 再调）：`SaveSlotCard.vue` 的 AI 解读正文移出左侧 `.row-main`，放在标题行下面占满整行；标题和「恢复 / 收起解读 / 重新解读」按钮仍在顶部同一行、靠右，不再让摘要挤在按钮左侧的窄列里。CSS `.save-slot .ai-card` 改成 `margin: 0 12px 10px`。
  - **窗口宽度**：`main.go` 的默认窗口从 1080×700 调宽到 1280×760，最小宽度 880→960；内容区和存档卡片有更多横向空间。
  - **列表标签**（2026-12-27 18:36 再调）：按用户反馈，`GameRow.vue` 的列表行只保留「网游」小标签，不再显示「含联机」；三种基础分类的筛选、分类树分组、搜索和详情页标题 badge 不变。
  - **验证与脱敏**：`go test ./internal/...`（summary 的 RPG Maker 测试、icon 的图标测试、此前的 gamemode/saves/scan 测试）、`go vet`、Mac vet、`vue-tsc`、`wails3 build` 全部通过；在 `bin\fix\data` 的临时副本上跑 Refresh 核对 8 款 RPG Maker 图标都已重新生成（Detective 等为 Steam 缓存图标、Tunnel/绯月为自定义 icon、一次性为 exe 图标）。测试里原先写的真实 SteamID 已换成虚构值，AGENTS 里的真实 Steam 账号目录改为 `<账号>`；确认改动里没有 API Key 或用户存档数据（`bin/` 本来就在 `.gitignore`）。`main.go` 默认窗口 1080×700→1280×760、最小宽度 880→960。18:36 删掉列表「含联机」标签后重跑 `vue-tsc`、`go test ./internal/...`、`wails3 build` 均通过；`bin\save-hub.exe` 18:36:37 重建（13,422,080 字节，SHA256 `4F7FB450FE0D149513C6F1D6FA18763FF2F9E26226141940509798CE1E10C83B`）；`bin\fix\save-hub.exe` 同步为同一份；用户当前运行的 18:20 版已改名为 `bin\fix\save-hub-old.exe`，关掉旧窗口后重开新版，旧文件可删。前端仍未在真实窗口里点新控件（CUA 授权此前超时），只做了类型检查和构建。
- 下一步：用户关掉旧窗口后打开 18:36 版 `bin\fix\save-hub.exe`（列表不再显示「含联机」标签，窗口更宽）；启动/重新嗅探会重取 RPG Maker 图标并补齐缓存；打开 Detective Girl 等 RPG Maker 存档卡片，同步/重新解读，确认图标和摘要内容；检查左侧三种基础分类和自定义分类是否好用。后续可做：`PleaseSubscribe` 若找到自定义图标来源再用；RPG Maker 单档恢复同时处理 `global.*` 索引；`葬花` 的 `SaveMessage.es3` 判定；重复/空壳条目（Dark Land 日志条目、Kagura 空壳、NIKKE 两条、觅长生test、Live2DViewerEX 等）合并清理；不把非游戏工具归进「纯单机」的方式。`docs/agent-progress-plan.md` 是之前草拟的 agent 接入方案草稿（未提交，仅供参考，实际以开发为准）。登录与云备份在这之后。
