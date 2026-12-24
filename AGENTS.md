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
- 存档模型：倾向「插槽」，一个插槽一个存档。
- 同步：只做手动备份，不做自动备份。

## 第一版必须守的两条

- **覆盖前自动留底**：恢复或覆盖本地存档前，自动把当前存档留一份，不能依赖用户点「是」。
- **游戏运行时不写存档**：检测到游戏在跑就拦住，或写入失败时回滚。

## 为日后对接留的余地

- 本地快照固定为「一个压缩包 + 一份元数据」（游戏、插槽、时间、大小、哈希），以后上传的就是这个包。
- 本地的游戏条目留一个外部标识（如 Steam AppID），以后才能对上服务端的游戏列表。
- 存档位置预设先内置在应用里，以后改成从服务端拉。

## 已知事实（2026-12-24 实测或查证）

- Windows 上存档常见位置：`%USERPROFILE%\AppData\LocalLow\<厂商>\<游戏>`（Unity 游戏）、Steam 的 `userdata\<账号>\<appid>\remote`、`Documents\My Games`、`Saved Games`、`%APPDATA%`。
- 存档体积很小：在用户本机扫到 32 个游戏的存档目录，近六成不到 100 KB，七成多不到 1 MB，最大 41.6 MB。特别大的只出现在模拟经营、大战略、重 mod 的游戏里（可到几百 MB）。所以单份存档设一个上限（如 200 MB）就够，不需要断点续传。
- 一个存档目录里常有多个存档位、游戏自己的多代 `.bak` 和日志。按整个目录打包是合理的，不必拆到存档位。
- 明确不支持的游戏类型：带内核级反作弊的网游、存档加密的 UWP / Xbox 应用、把存档写在注册表里的老游戏、存档目录里混着创意工坊内容的。

## 本机环境（用户的 Windows 开发机，2026-12-24 已装好）

- Go 1.27.5，用户级安装：`%LOCALAPPDATA%\Programs\Go\bin`。模块代理 `GOPROXY=https://goproxy.cn,direct`（用 `go env -w` 写的）。
- Wails CLI v3.2.0：`%USERPROFILE%\go\bin\wails3.exe`。两个目录都已加进用户 PATH，新开的终端才生效。
- WebView2 运行时 147 已有。npm 10.9.7，registry 是 npmmirror。
- 没装的可选项：NSIS（打安装包时才需要）、签名工具。
- 网络受限：Go 模块走 goproxy.cn，npm 走 npmmirror，GitHub 时通时不通。
- git 全局配置里 `core.autocrlf=true`，换行符警告属正常；全局 `user.name` 是真名，不要用。

## 常用命令（仓库根目录）

- `wails3 dev`：开发模式，热更新，前端开发服务器端口 9245。
- `wails3 build`：构建到 `bin/save-hub.exe`（已验证约 11 MB，可启动）。
- `wails3 doctor` 检查依赖；`wails3 task --list` 列出全部任务。
- 前端在 `frontend/`，用 npm。Go 侧的绑定会生成到 `frontend/bindings/`，需要提交。
- 改了 `build/config.yml` 的 `info` 后，跑 `wails3 task common:update:build-assets`。

## 约定

- 提交作者名用仓库级配置的 `crazystudent13`，**不要用真名**，也不要改全局配置。
- 提交信息沿用 nest-article 的规范：中文 Conventional Commits，`<type>(<scope>): <主题>`，首行不超过 72 字符、无破折号、无 AI 署名，正文空一行后逐条用 `- `；一条提交只做一件事。type 白名单同 nest-article（`feat` `fix` `refactor` `perf` `style` `docs` `test` `chore` `revert`）。scope 暂定 `app`（Go 侧）、`frontend`、`repo`，用户可以调整。细则见 [.agents/skills/commit/SKILL.md](.agents/skills/commit/SKILL.md)，用户说「提交」时按它来。
- 只在本地提交。推送、发版要用户另行发话。
- 命名要简洁（kebab-case）。界面偏好小圆角，不喜欢胶囊形（用户在 nest-article 里的一贯要求）。

## 当前进度

- 2026-12-24：项目骨架由 `wails3 init` 生成，构建通过，`bin/save-hub.exe` 和 `wails3 dev` 都已验证能起来。`main.go` 和 `frontend/src/` 还是模板自带的演示代码，没有任何业务功能。
- 下一步：从「嗅探本机存档目录」开始做第一版。
