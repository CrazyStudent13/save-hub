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
- 下一步：用户试用这一版，按反馈调整嗅探规则和预设（`internal/scan/` 里的 `noise.go`、`preset.go`）。摘要如果试用后觉得不够用就到此打住，后续再考虑给 agent 接原始内容让 AI 分析；登录与云备份在这之后。
