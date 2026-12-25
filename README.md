# WorkBuddy 管家（macOS 版）

> Windows 原版：[3155498108/workbuddy-one](https://github.com/3155498108/workbuddy-one)
> 底座：[linguo2625469/workbuddy2api-panel](https://github.com/linguo2625469/workbuddy2api-panel)（更上游 [Sliverkiss/workbuddy2api](https://github.com/Sliverkiss/workbuddy2api)）

这是 WorkBuddy 管家的 **macOS 移植版**：保留 Windows 原版的全部功能——WorkBuddy 桌面客户端账号一键切换、统一 Web 界面、对话同步、自动更新、API 网关面板——把平台相关实现全部换成了 macOS 写法。核心能力（账号池、模型转发、Web 管理面板、OAuth 登录、熔断冷却、签到保活、积分调度、会话粘性）仍来自上游，**没有重写**。

---

## 下载与安装

不想自己编译的，用构建脚本产出的现成包（`dist/` 目录）：

| 文件 | 用途 |
| --- | --- |
| `WorkBuddyOne-v1.0.18-macos.pkg` | **标准安装包**：双击 → 继续 → 自动装进「应用程序」 |
| `WorkBuddyOne-v1.0.18-macos.dmg` | 打开后把 `WorkBuddyOne.app` 拖进「应用程序」 |
| `WorkBuddyOne-v1.0.18-macos-app.zip` | 解压出 `WorkBuddyOne.app`，拖进「应用程序」 |
| `WorkBuddyOne-v1.0.18-macos.zip` | 自动更新用的资产（里面是裸 Mach-O 通用二进制） |

首次运行：

```bash
# 如果从浏览器下载，去掉隔离属性（或用「右键 → 打开」）
xattr -dr com.apple.quarantine /Applications/WorkBuddyOne.app
open /Applications/WorkBuddyOne.app
```

> 程序是 **ad-hoc 签名**（没有 Apple 开发者证书），首次打开 macOS 会拦一下：在「系统设置 → 隐私与安全性」里点「仍要打开」，或右键 App → 打开。
> 请先把 App 放进「应用程序」再运行：从 Downloads 或 zip 里直接打开会触发 App Translocation（只读随机路径），自动更新会替换不了程序本体。

程序**不需要安装 Go、Node 或任何运行时**：

- 界面是调用本机已有的 Chrome / Edge / Brave / Chromium，以 `--app` 模式打开独立窗口（优先 Chrome）；
- 程序是 universal 二进制（arm64 + amd64），Intel 与 Apple Silicon 都能跑；
- 数据读写只需要 macOS 自带的 `/usr/bin/sqlite3`。

装好后你会在**启动台 / 应用程序**里看到「WorkBuddy 管家」（运行期间 Dock 和 Cmd+Tab 里也有它）：

- 点击 Dock 图标（或再次从启动台/Spotlight 打开）会把管家窗口叫到前台；
- 菜单栏「WorkBuddy 管家 → 显示窗口 `Cmd+0`」「退出 WorkBuddy 管家 `Cmd+Q`」；
- 管家界面本身是 Chrome/Edge 的 `--app` 独立窗口，所以 Dock 里同时会看到浏览器图标。

首次运行会在数据目录生成 `config.json`（含随机 `sk-` 密钥）、`profiles/`、`backup/`、`data/`。

### 数据放在哪

| 运行方式 | 数据目录 |
| --- | --- |
| `WorkBuddyOne.app`（正常安装） | `~/Library/Application Support/WorkBuddyOne/` |
| 裸二进制直接跑 | 二进制所在目录 |
| 设了 `WBONE_HOME` 环境变量 | 用它（开发/测试） |

App 包（`Contents/`）保持只读、干净，配置和账号快照不会写进去。

---

## 界面

左侧导航两页：账号切换 / API 面板。切到面板时侧栏收成 58px 图标条，把宽度让给原来的面板，面板顶部多一条工具栏，直接给出接口地址和密钥，一键复制。关窗口即整个程序退出。

底部状态栏：`服务运行中 · 可用 2/2 · 端口 7863`；右上角：当前登录身份。

---

## 它解决什么问题

`workbuddy2api-panel` 管的是"服务端账号池"——把多个 CodeBuddy 账号变成 OpenAI 兼容 API，在里面选号是通过模型名前缀 `cn:` / `global:` 自动挑的。

但日常还有另一件事：**在 WorkBuddy 桌面客户端里换号**。客户端换号必须退出登录、扫一次码、等一遍初始化，切四五个号就是十几分钟。

这个项目就是补上这一块的：把每个号登录后的凭据存成快照，之后一键覆盖 + 重启客户端，几秒钟完成。**不用 API，也不影响 API 那套。**

---

## 五个功能（与 Windows 原版一致）

### 1. 账号切换（核心）

macOS 客户端把登录态存在：

```
~/.workbuddy/auth/<product>.info                                   # WorkBuddy 5.13.1+
~/Library/Application Support/CodeBuddyExtension/Data/Public/auth/<product>.info  # 5.13 及更早
```

5.13.1 起客户端把凭据迁到了 `~/.workbuddy/auth`（本机 5.13 已核对），旧目录会留一份过期副本。管家会自动挑 **`.info` 最近被写入的那一处**，两个版本都能用。

其中 `account.uid / uin` 是明文，`accessToken / refreshToken / nickname` 是客户端自己的 AES-GCM 信封（`$wbEncrypted`）。所以做法和 Windows 版一样：**整份文件搬运，不解密、不伪造**。

- 保存：把当前 `.info` 复制到 `profiles/<uid>/`
- 切换：先备份当前登录态 → 覆盖目标账号的快照 → 重启客户端
- 只处理国内版（`workbuddy-desktop`），国际版线路不碰
- **快照会自动跟着客户端续期**：每 3 分钟（切号后 8 秒、40 秒各补一次）把活动登录态同步进快照

> 注意：面板 `auths/*.json` 里的明文 token **无法**用来伪造客户端登录态。只有真的在客户端里登录过的账号，才能被保存和切换。

#### 登录态能保存多久

`.info` 里有三个明文时间戳：

| 字段 | 含义 |
| --- | --- |
| `expiresAt` | access token 到期（实测约 28 天） |
| `refreshExpiresAt` | refresh token 到期，每成功续期一次重置为「当时 + 窗口」 |
| `lastRefreshTime` | 上次续期的时刻 |

**窗口内（实测 60 天）在客户端里打开过这个账号一次，它就一直是活的**；超过窗口没动过，就必须重新登录。界面上每个账号会直接显示「登录态还剩 N 天」，剩 7 天变黄、过期变红。

两个容易踩的点：

- **没过期也可能要重新登录**。客户端每次续期都会换一份新 refresh token，旧的随即作废。如果快照里存的是已经被换掉的那份，切过去照样会被要求登录。自动同步快照就是为了堵这个洞。
- **别在客户端里手动切号**。手动切会直接覆盖 `.info`，被切走的那个账号的 token 就永久丢了（管家没机会保存）。换号请用本程序。

### 2. 统一界面

`/` 是管家统一界面，`/accounts/api/*` 是账号接口，`/v1/*`、`/panel/*`、`/healthz` 原样交给网关，全部复用同一条 `http.Server`、同一个端口（默认 `127.0.0.1:7863`），没有跨源 iframe。

界面窗口用 Chrome / Edge 的 `--app` 模式拉起，放在独立**进程组**里：

- **判活三重判据**：主进程还活着 / 进程组里还有渲染等子进程 / 页面 20 秒内发过心跳，任一成立就认为窗口还在；启动后有 10 秒宽限期，判死前连查 3 次。
- **收尸**：`kill(-pgid)` 整组结束，再按本次专属 `--user-data-dir` 兜底 `pkill`，不留孤儿窗口；窗口关闭 → 管家退出 → 临时 profile 删除。
- **单实例**：再点一次 App，新进程发现端口上已有自己，POST `/accounts/api/focus` 把既有窗口叫到前台后退出；旧窗口刚关、实例还在心跳宽限期时，旧实例会立即让位，新窗口约 2 秒出来。
- **异常退出清理**：`data/browser-<pid>` 目录名带属主 pid，属主已不在的残留目录下次启动直接清掉。

### 3. 对话同步（可选，默认关）

WorkBuddy 的对话按账号隔离：`~/.workbuddy/workbuddy.db` 的 `sessions` 表带 `user_id`，侧栏按当前登录账号过滤，所以换号之后历史看着像"清空"了。

打开开关后，每次切号会把全部**本地**会话（`sessions`）和空间（`spaces`，5.12+ 侧栏按空间分组）的 `user_id` 归到新账号，历史就跟着走。这是"搬家"不是"复制"——历史只有一份，始终属于当前账号。`transport='cloud'` 的云端会话不动。

改动前会自动备份数据库到 `backup/workbuddy-db-<日期>.db`。

macOS 版通过系统自带的 `/usr/bin/sqlite3` 访问数据库（无 cgo、无第三方驱动），归户在一个 `BEGIN IMMEDIATE … COMMIT` 脚本里一次执行，失败自动回滚 / 降级。

### 4. 自动更新

侧栏底部一直显示当前版本。**全自动**：每天启动后静默查一次，查到新版本就直接下载、替换、自己重启。**只换程序本体**，账号快照、配置、对话记录都不动。

macOS 版适配：

- 资产命名 `WorkBuddyOne-vX.Y.Z-macos.zip`，zip 里是裸 Mach-O 可执行文件（或 `.app/Contents/MacOS/WorkBuddyOne`）；取出后校验 Mach-O 文件头（含 universal fat 头）并补上可执行位。
- 查版本仍走「302 Location + 并发加速源，取最大版本号」零 API 配额路径；如果新 tag 来自上游但**还没有发布 Mac 安装包**（HEAD 资产地址 404 / 资产列表里没有 `-macos.zip`），只把状态标成「无更新」，不会误报可更新。
- 替换顺序不变：旧的改名成 `WorkBuddyOne.old-<pid>-<序号>` → 新的改名到位 → 拉起新进程（带 `WBONE_UPDATE_HANDOFF=1` 等端口释放）→ 成功后才关旧窗口；任何一步失败回滚并保留窗口与报错。
- 自建源仍用 `WBONE_UPDATE_FEED` / `data/prefs.json` 的 `update_feed`；加速源、镜像记忆、断点续传、停滞检测与 Windows 版一致。

> 默认 `updateRepo` 指向上游仓库（目前只发 Windows 包，所以日常会表现为「无更新」）。你把自己的 Mac 包发到自己的 Release 后，把 `cmd/wbone/update.go` 里的 `updateRepo` 改成你的仓库，或配置 `update_feed` 即可。

### 5. 任务中心：新任务自动跟上

与上游一致：`expert_use_*` 系列按任务 `jump_url` 里的权威专家 id 自动召唤，新上架的活动专家任务零改动生效。

---

## macOS 版相对 Windows 版改了什么

| 位置 | Windows 原版 | macOS 版 |
| --- | --- | --- |
| `cmd/wbone/main.go` + `cocoa_darwin.m` | Win32 API 枚举窗口 / 进程树、`MessageBoxW` | AppKit 菜单栏 / Dock 图标 / 重新打开唤出 + 进程组判活 + JXA `NSRunningApplication` 激活窗口 + `osascript` 弹窗 |
| `cmd/wbone/job.go` | Job Object `KILL_ON_JOB_CLOSE` | `Setpgid` 独立进程组 + `pgrep -g` 计数 + `kill(-pgid)` / 专属 profile `pkill` |
| `cmd/wbone/accounts.go` | `%LOCALAPPDATA%\CodeBuddyExtension\...`、`tasklist`/`taskkill`、`MoveFileExW` | `~/.workbuddy/auth/`（5.13.1+，自动回退旧目录 `~/Library/Application Support/CodeBuddyExtension/...`）、`pgrep`/`pkill`、`open -na WorkBuddy.app`、`os.Rename` |
| `cmd/wbone/convsync.go` + `sqlite_darwin.go` | `winsqlite3.dll` 系统调用 | `/usr/bin/sqlite3` CLI（`BEGIN IMMEDIATE` 脚本一次执行，无 cgo） |
| `cmd/wbone/update.go` | `Win64.zip` / PE 头 / 覆盖正在运行的 exe | `-macos.zip` / Mach-O 头 / 替换正在运行的 Mach-O + 可执行位 |
| 数据目录 | exe 同目录 | `.app` 运行时 `~/Library/Application Support/WorkBuddyOne`（`WBONE_HOME` 可覆盖） |
| 打包 | `rsrc.syso`（图标+manifest+版本）、`WorkBuddyOne.exe` | `WorkBuddyOne.app`（Info.plist + `AppIcon.icns` + ad-hoc 签名）+ universal 二进制 + zip/dmg |

业务逻辑（账号筛选、权威线路、快照同步、登录态寿命、端口顺延、单实例、更新源切换、任务中心）全部保持原样，原有单测全部保留并通过（仅按 macOS 语义更新了夹具）。

---

## 构建

需要 Go 1.22+（开发时用 1.26）和 Xcode Command Line Tools（提供 `clang`，用来编译 Dock 图标/菜单栏用的 AppKit 胶水 `cocoa_darwin.m`），在 macOS 上执行：

```bash
chmod +x scripts/build-macos.sh
./scripts/build-macos.sh
```

脚本会：

1. 用 `clang -arch` 交叉编译 `darwin/arm64` 与 `darwin/amd64` 两份二进制（只有 AppKit 胶水走 cgo，其余纯 Go），再 `lipo` 合成 universal；
2. 断言二进制里含源码版本号 `appVersion`；
3. 组装 `dist/WorkBuddyOne.app`（`packaging/macos/Info.plist` 注入版本、`AppIcon.icns` 由原 `app.ico` 转出）；
4. `codesign --force --deep --sign -` 做 ad-hoc 签名并校验；
5. 产出 `dist/WorkBuddyOne-v<ver>-macos.zip`（自动更新资产）、`-macos-app.zip`、`-macos.dmg`、`-macos.pkg`（标准安装器）和 `checksums.txt`。

手动编译只需要一条：

```bash
go build -trimpath -ldflags "-s -w" -o WorkBuddyOne ./cmd/wbone
```

测试：

```bash
go test ./cmd/wbone ./internal/...
```

> 已知：上游 `internal/server` 的 `TestModelsEndpoint` 在当前树上就是失败的（与本移植无关，未改动该包）。

---

## 运行

1. 登录 WorkBuddy 客户端 → 打开 `WorkBuddyOne.app` → 点「保存当前登录」
2. 在客户端里换号登录 → 再点一次「保存当前登录」
3. 之后在卡片上点「切换到此账号」，自动关客户端、换凭据、重新拉起
4. 想用 API 就切到「API 面板」，地址和密钥在顶部工具栏

常用环境变量：

| 变量 | 作用 |
| --- | --- |
| `WBONE_HOME` | 覆盖数据目录（测试 / 多开） |
| `WBONE_UPDATE_FEED` / `WBONE_UPDATE_MIRROR` / `WBONE_UPDATE_TOKEN` | 自定义更新源 / 加速前缀 / GitHub token |
| `WBONE_SQLITE3` | 覆盖 sqlite3 可执行文件路径 |
| `WBONE_AUTH_DIR` | 覆盖客户端登录态目录（默认自动探测新旧两处） |
| `WBONE_UPDATE_HANDOFF` | 更新接棒内部使用，不用手动设 |

---

## 安全

- `profiles/` 里是**可直接登录你账号的凭据文件**（虽然是加密信封，但覆盖回去就能用）。不要提交、不要分享、不要传到网盘。`.gitignore` 已排除 `profiles/`、`auths/`、`config.json`、`dist/`。
- 程序默认只监听 `127.0.0.1`，不要改成 `0.0.0.0` 暴露到局域网。
- 对话同步会改写 `workbuddy.db` 的 `user_id` 字段，属于非官方用法，出问题用 `backup/workbuddy-db-*.db` 还原。介意就别开。
- App 是 ad-hoc 签名、未公证；只从你自己信任的来源获取安装包。

## 致谢与许可

- Windows 版：[3155498108/workbuddy-one](https://github.com/3155498108/workbuddy-one)
- 底座：[linguo2625469/workbuddy2api-panel](https://github.com/linguo2625469/workbuddy2api-panel)
- 更上游：[Sliverkiss/workbuddy2api](https://github.com/Sliverkiss/workbuddy2api)
- 上游文档完整保留在 [`README.upstream.md`](./README.upstream.md)
- 沿用上游的 MIT License，见 [LICENSE](./LICENSE)

本项目与腾讯、WorkBuddy / CodeBuddy 官方无任何关联，纯本地工具，自用为主。
