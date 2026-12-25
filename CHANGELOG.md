# 更新日志

## macOS 移植版（v1.0.18-macos，2026-12-25）

基于 Windows 原版 v1.0.18 全量移植，功能不变，平台相关实现替换为 macOS 写法：

- **窗口与进程**：Win32 枚举 / Job Object → 独立进程组（`Setpgid`）+ `pgrep -g` 计数 + `kill(-pgid)`；`NSRunningApplication` 激活窗口；`osascript` 弹窗。
- **客户端控制**：`tasklist` / `taskkill` / `MoveFileExW` → `pgrep` / `pkill`（先 TERM 后 KILL）/ `open -na WorkBuddy.app` / `os.Rename`。
- **登录态目录**：`%LOCALAPPDATA%\CodeBuddyExtension\Data\Public\auth` → `~/.workbuddy/auth`（WorkBuddy 5.13.1+ 新位置，本机 5.13 已核对）；自动回退旧目录 `~/Library/Application Support/CodeBuddyExtension/Data/Public/auth`，两处并存时按 `.info` 最近写入时间选活动目录。
- **对话同步**：`winsqlite3.dll` → 系统 `/usr/bin/sqlite3` CLI，无 cgo；`BEGIN IMMEDIATE` 脚本一次执行，失败回滚 / 降级只归会话；实测本机 5.13 数据库 schema（`sessions` + `spaces`）一致。
- **自动更新**：资产 `-macos.zip`，Mach-O 文件头校验，补齐可执行位；新 tag 没有 Mac 包时不再误报可更新。
- **数据目录**：`.app` 运行时用 `~/Library/Application Support/WorkBuddyOne`（`WBONE_HOME` 可覆盖），App 包保持只读。
- **打包**：`scripts/build-macos.sh` 产出 universal 二进制、ad-hoc 签名的 `WorkBuddyOne.app`、自动更新 zip、app zip、dmg、pkg 安装器和 checksums。
- **退出/清理**：`shutdown` 用 `sync.Once` 防并发重入；等浏览器进程退出再删临时 profile，并清理属主已不存在的 `data/browser-<pid>` 残留。
- **修复 Finder 启动后工作目录为 `/`**：网关默认配置里的 `./auths`、`./data/...` 都是相对路径，从 .app 启动时面板「添加账号」会报 `mkdir auths: read-only file system`；启动时先 `chdir` 到数据目录，与 Windows 版「exe 同目录即工作目录」一致。
- **标准 macOS GUI 应用**：去掉 `LSUIElement` 隐藏，加入 AppKit 胶水（`cocoa_darwin.m`）——现在会出现在启动台 / 应用程序 / Dock（运行中）/ Cmd+Tab，带菜单栏「显示窗口 Cmd+0」「退出 Cmd+Q」；再次点图标或 `open -a` 已运行实例会唤出 Chrome 窗口，Cmd+Q / AppleScript 退出走正常收尾。
- **防 Chrome `--restart` 孤儿**：`killBrowser` 被 SIGTERM 的 Chrome 偶尔会以 `--restart` 在新进程组自拉起；改为静默 500ms 内持续补刀（最多观察 2 秒），并处理 SIGTERM/SIGINT 正常收尾。

---

覆盖 2026-10-21 至 2026-12-23，共 **v1.0.3 → v1.0.18** 十六个版本。
其中 10-24 一天发了七个，全部由真实故障驱动——每个版本对应一个用户实际遇到的问题。

四条主线：
1. **自动更新从「有」到「真能用」**（v1.0.3 → v1.0.8，连续修了五个独立 bug）
2. **登录态寿命可视化**（v1.0.9 / v1.0.14 / v1.0.15）
3. **启动与切号稳定性**（v1.0.10 闪退、v1.0.11 切不回去 + 端口占用）
4. **任务中心跟上活动任务**（v1.0.12 无畏契约 + 猫猫旅行、v1.0.16 分享技能、v1.0.18 发现应用）

> 本文件与 GitHub Releases 已同步：总览表发布在
> [v1.0.10](https://github.com/3155498108/workbuddy-one/releases/tag/v1.0.10)
> 的说明顶部，各历史版本的 Release 说明也都加上了回到总览的导航行。

---

## 总览

| 版本 | 时间 | 类型 | 一句话 |
|---|---|---|---|
| v1.0.3 | 10-21 20:39 | 新功能 | 加自动更新：查版本、下 zip、换 exe、接棒重启 |
| v1.0.4 | 10-24 00:22 | 修 bug | 网关 401 不再「假装成功」，可自愈一次 |
| v1.0.5 | 10-24 00:49 | 新功能 | 自动更新加「自动安装」开关（后被 v1.0.7 废弃） |
| v1.0.6 | 10-24 01:07 | 修 bug | 修「从 1.0.3 起就更新不了」的两个真凶 |
| v1.0.7 | 10-24 11:16 | 重构 | 查版本不再走 GitHub API（修 403），更新改全自动 |
| v1.0.8 | 10-24 11:43 | 修 bug | 修「更新后窗口关了就不启动」+ 国内多源下载 |
| v1.0.9 | 10-24 12:18 | 新功能 | 显示登录态剩余天数 + 自动同步被轮换的 token |
| v1.0.10 | 10-24 12:44 | 修 bug | 修「第一次启动闪退，第二次才行」 |
| v1.0.11 | 10-28 19:xx | 修 bug | 修 issue #1：两个账号都「正在使用」切不回去 + 端口占用直接退出 |
| v1.0.12 | 10-30 01:00 | 修 bug / 新功能 | 修「无畏契约拼豆专家任务做不了」+ 猫猫旅行常驻巡检（自动派猫） |
| v1.0.13 | 10-30 09:15 | 修 bug | 猫猫旅行按「一天只能派一次」收紧补派 + 巡检失败 5 分钟重试 |
| v1.0.14 | 10-30 09:20 | 修 bug | 登录态剩余天数四舍五入（60 天不再显示成 59）+ 提示给出到期日 |
| v1.0.15 | 10-30 09:30 | 改进 | 卡片直接标「N 天未续期 · 建议先切过去打开一次」（≥3 天） |
| v1.0.16 | 11-14 16:xx | 新功能 | 支持新任务「分享一个技能给好友」（skill_share，11-18 截止） |
| v1.0.17 | 12-10 07:xx | 修 bug | 修 5.12 客户端对话同步失效：空间表也要一起归户 |
| v1.0.18 | 12-23 11:xx | 新功能 | 支持新任务「体验 WorkBuddy『发现应用』」（Buddy_APP_Click）+ 修 enter_click 字段 |

---

## v1.0.18 — 支持活动任务「体验 WorkBuddy『发现应用』」

**来源**：用户反馈新任务（客户端 5.12.3+）——「点击左上角『发现应用』进入任意一个
Buddy 应用」。任务中心此前扫不到。

**逆向与实测**（客户端 5.13.1 asar + 两账号真机）

1. 任务 code `Buddy_APP_Click`，`jump_url=workbuddy://home?openBuddySwitcher=true`，
   `target/current` 为 0，事件型判定
2. 判据是 buddyapp 事件链里的 `buddyapp_enter_click`（与老任务 Buddy_App 同链：
   discover_click → show → enter_click）；**必须先 accept**，不 accept 只报事件不进进度
3. **关键变化**：5.13.1 里 `isFirstPage` 从字符串 `"1"` 改成了布尔 `true`，
   旧格式会被服务端格式校验整条丢弃（`code 10001 dropped=1`），整批上报直接报错
   —— 也就是说老的 Buddy_App / Buddy_App_QQ 事件链在 5.13 客户端下也一并坏了
4. accept 后单发一条 `buddyapp_enter_click`（布尔版）即 0/0 → 1/1，两账号各领到
   +50 积分 +5 能量

**改了什么**

- `DesktopBuddyAppSequence`：`isFirstPage: true`（布尔），修复整批被丢
- 动作码表新增 `Buddy_APP_Click`（复用 `runBuddyApp`），任务中心可扫描/一键完成
- `runBuddyApp` 内先对 Buddy_APP_Click / Buddy_App / Buddy_App_QQ 报名（失败不阻塞）
- 新增 2 个测试：enter_click 布尔类型回归 + 三个 Buddy 任务都还在码表里

**边界**：活动随时可能下线；老任务 Buddy_App → Buddy_App_QQ → Buddy_APP_Click 共用一组事件。

---

## v1.0.17 — 修「对话同步失效」（客户端 5.12 把侧栏改成了空间分组）

**现象**：切号后侧栏一片空白，历史没跟着过去。开关是开的，「立即同步」也点了，界面还显示
「全部 N 条都在当前账号名下」——但侧栏就是没有。

**根因**：WorkBuddy 5.12 起侧栏改成「空间（spaces）优先」：

1. 新增 `spaces` 表，**自带 `user_id`**；空间列表按 `user_id = 当前账号` 过滤
   （`activeSpaceBaseConds` = userId + transport='local' + deletedAt 为空或负数 + status='active'）
2. 会话多了 `space_id` 列，空间里的会话按 `(userId, spaceId, deletedAt)` 索引取
3. 旧版同步只 `UPDATE sessions SET user_id`，空间仍挂在旧账号 → 会话被留在一个
   「当前账号看不见的空间」里，侧栏自然一条都不显示

真实数据可以直接看到这个假安全状态：86 条会话全在 A 名下，但 26 个空间在 A、1 个在 B；
切到 B 的瞬间就反过来——26 个空间留在 A，会话全归 B，侧栏整片空白。

**改了什么**

1. `claimConversationsAt` 同步改两张表：`sessions.user_id` + `spaces.user_id`
   （同事务、同样只动 `transport='local'`，云空间不碰）
2. 老客户端没有 `spaces` 表时跳过，不因此判失败
3. 空间改不动时只降级（会话照旧归户），把原因带进返回和日志，不做整体回滚
4. 统计侧新增空间口径：界面会对「会话都归户了、空间还挂在别的账号」单独提示，
   不再误报「全部都在当前账号名下」
5. 5 个新测试：真实 schema 副本归户（93 会话 / 26 空间，二次运行 0 改动）、
   缺表降级、非法 uid 拒绝、`tableExists`、界面提示不再假安全

**验证**：真实库副本上跑通并幂等；两个新表的改动在同一事务内，失败自动回滚；
旧库（无 spaces）不受影响。

---

## v1.0.16 — 支持活动任务「分享一个技能给好友」

**来源**：用户反馈任务中心出现新任务（截止 11-18）——「升级到电脑端至 5.9.0
或以上版本，前往「技能」列表点击任意一个技能，进入详情页通过「分享」发送
技能给好友」。任务中心此前扫不到它，因为码表里没有对应动作。

**逆向与实测**（客户端 5.9.5 asar + 两账号真机）

1. 任务 code 是 `skill_share`，`jump_url=workbuddy://skill`，`target/current` 均为 0
   ——说明它不是计数型，而是「事件型」判定
2. 判据事件是 analytics 的 `skill_share_channel_action`，走 `/v2/report`
   桌面指纹通道，字段
   `{skillId, skillName, skillType, skillSource, action, panelAction, panelType, isSuccessful, cost, id, actionAt}`
3. **单发这一条事件即 0/0 → 1/1 点亮**（两账号各自验证：一个走完整三事件链，
   一个只发这一条），不需要真实分享码、不需要好友接收、不需要微信授权
4. 「仅 5.9.0+ 可参与」是**前端门**：服务端不校验，指纹里 ideVersion 还是 5.5.6
   照样计数（两账号均点亮并成功领奖）
5. 技能 id 必须是平台真实存在的条目（编造 id 不计数）——所以先查市场详情
   `POST /portal/operation-platform/market/skill/get-by-ids`，取真实
   `skill_id/display_name_zh/source`，查不到才回落到内置常量

**改了什么**

- 新增 `internal/upstream/skill.go`：技能市场详情查询 + 分享事件构造
  （`DesktopSkillShareEvents`，按真实客户端顺序输出 detail_show → entry_click →
  channel_action，渠道映射 wechat/qrcode/link/browser → 面板类型）
- 新增 `runSkillShare`：accept（失败不阻塞）→ 查真实技能身份 → 上报事件
- 动作码表新增 `skill_share`，任务中心即可扫描 + 一键完成
- 推送后由面板既有流程回读进度并自动领奖（两账号实测各 +100 积分 +5 能量）

**边界**：活动 11-18 截止；活动下线后 `detail` 里不再下发该任务，码表保留不影响
其它任务（`growthPending` 只处理列表里真实存在的任务）。

---

## v1.0.15 — 把「超过 3 天没续期 → 建议先切过去打开一次」放进界面

**来源**：用户要求「把这段话加上」（指 v1.0.14 说明里那句判断办法）。

v1.0.14 那句话只写在了使用说明和 Release 里，界面上看不到。这一版把它做成看得见的东西。

### 改法

1. **卡片黄色标签**：`last_refresh_at` 距今 ≥ 3 天时，卡片多一个
   `<span class="tag warn">N 天未续期 · 建议先切过去打开一次</span>`，悬停给出完整原因
   （refresh token 一次性轮换、到期日看着安全也会被顶掉）与处置办法。
2. **登录态标签的悬浮提示**：无论剩多少天，都能看到「判断办法：今天/1 天前放心切；
   超过 3 天没续期 → 建议先切过去打开一次让它续期，再切回来」。
3. **切号提示（Go 侧）**：`credNote` 在 `idleDays >= credStaleDays`（常量 3）时，
   把结尾从「万一被要求重新登录，登一次就会重新计时」换成
   「已经 N 天没续期，直接切过去大概率要求重新登录——建议先切过去打开一次
   WorkBuddy 让它续期（1 分钟），之后再切就顺畅了」。
4. 阈值抽成 `credStaleDays` 常量，与 ui.html 的 `idleDays >= 3` 同值；
   界面注释指向它，测试两侧都盯。

### 为什么不在 1 天时就催

每天弹同一句等于没提示。3 天是「可能已经被别处顶掉」和「还不烦人」之间的折中，
且与卡片标黄阈值（7 天到期）互不重叠——一个看还剩多久，一个看多久没续。

### 测试

- `TestCredNoteStaleAdvice`：4 天前续期 → 提示含「建议先切过去打开一次」；
  2 天前续期 → 不含（不催）
- `TestUIStaleHint`：ui.html 含该文案、阈值为 `idleDays >= 3`、`${staleTag}`
  确实插进了卡片模板
- 既有 `TestCredNote` / `TestRoundDaysNoOffByOne` / `TestUIUsesRoundedDays` 仍过

---

## v1.0.14 — 登录态天数差一天：截断改四舍五入，并说明 60 天窗口

**来源**：用户提问「还有我切换账号的登录态对吗，还有 59 天？你确认一下对不对」。

### 核对结论：数值是对的，显示差了一天

直接读客户端真实凭证（`auth\workbuddy-desktop.info`）与我们的快照：

| | expiresAt（access） | refreshExpiresAt | lastRefreshTime |
|---|---|---|---|
| Joker（当前活动） | 11-29 09:09 | **12-29 09:09** | 10-30 09:09 |
| 林文海 | 11-28 20:52 | **12-28 20:52** | 10-29 20:52 |

Joker 的 refresh token 是今天 09:09 续的、到 12-29 09:09，整 **60 天**；查询时刻
剩余 59.999… 天。卡片用 `Math.floor` 截断 → 显示 59。**数值来源正确，取整错了。**

顺带发现上游把续期窗口从 30 天改成了 60 天（1.0.9 时代的「滚动 30 天」注释已过期），
界面提示「切过去打开一次就重新续 30 天」也是错的。

### 改法

- `ui.html`：`Math.floor(leftMs/86400000)` → `Math.round(...)`；窗口天数按数据算
  （`expires_at - last_refresh_at`），不再写死 30；tooltip 补「续期窗口 N 天」
  与「还剩很多天不代表不用登录」的说明。
- `accounts.go`：新增 `roundDays()`（四舍五入，>0 且不足一天按 1 天，已过期保持负数），
  `credNote` 与 `credWarnShort` 统一用它；`credNote` 文案补到期日
  「登录态还剩 60 天（12-29 到期）」。

### 测试

- `TestRoundDaysNoOffByOne`：60 天 - 1 秒 → 60；59 天 23 小时 → 60；
  59 天 11 小时 → 59；30 分钟 → 1；已过期 → 保持负数
- `TestUIUsesRoundedDays`：ui.html 必须含 `Math.round(leftMs / 86400000)`、
  不得含 `Math.floor(leftMs / 86400000)`、不得写死「重新续 30 天」
- 全量 go test（cmd/wbone / panel / scheduler）通过

### 附带说明（写进使用说明 FAQ 9）

天数 = refresh token 的硬到期，不是「一定不用重新登录」。refresh token 一次性
轮换，别处登录过就会把快照里那份顶掉；真正该看的是卡片上「N 天前续期」这半句。

---

## v1.0.13 — 猫猫旅行按「一天只能派一次」收紧补派逻辑

**来源**：用户纠正：「我的意思是，猫猫旅行本来就是一天只能派一次」。

### 前提确认（真实状态取证）

09:08 查两个账号的真实状态：`state=idle`、`daily_limit_reached=true`、
`record_id=0`。也就是今天那一次已经在凌晨用掉了（00:36 / 00:47 各派了一趟，
到站后已领奖），现在在家待着等明天 00:00 重置——这是**正常**状态，不是漏派。

因此 v1.0.12 里「领完立刻再派」的表述是错的：一天只有一次机会，绝大多数情况
（9 点派 → 12 点到站 → 12 点领奖）领完就已经不能再派了。

### 改法一：补派前先看「今天的次数还在不在」

`daily_limit_reached` 记的是「今天派过没有」，与领奖无关，所以**领奖前那份
状态已经给出答案**。改成 `travelDepartAgain(a, quotaFree)`：

- `quotaFree=false`（今天已派过，常态）→ 直接返回，**不再多发一次 status 请求**，
  也不再打那句容易被误读的 `re-depart skipped (daily limit reached after claim)`；
- `quotaFree=true`（只有「昨天派出、今天凌晨到站」这种跨天情况）→ 才重查状态并
  把今天的唯一一次用掉。

顺带把 `travelClaim` 改成返回 `(claimed, err)`：到站却缺 `record_id` 这类异常
按 skip 处理（claimed=false 且 err=nil），不在异常态上再叠一个派出动作。

### 改法二：巡检整趟失败不再干等一个完整间隔

前面那个前提还有一层含义：一天只有一次机会，**错过的代价很大**。原来常驻巡检
失败后要等 60 分钟才重试。今早 09:01 就真撞上了——程序启动即补的那趟
`buddy/info` 直接 `EOF`（网络瞬断），要是没有短退避，今天这一次会被推到 10:01。

改成 `RunTravelNowReport() (total, failed)`：只有真正打到上游并拿回错误才算失败
（在途 / 当日已派满 / 未知状态这些 skip 不算，重试也没用）。有失败就退到
`travelRetryDelay`（5 分钟）重试，**不改用户配的 60 分钟间隔**，日志写明
「巡检 N/M 个账号失败，5m0s 后重试」。

### 测试

- 状态机表新增「领奖前当日已派满 → 不重查」（断言 status 只调 1 次，钉住省请求这件事）
- 新增 `TestTravelAutoRetriesSoonAfterFailure`（间隔配 10s、失败退避 30ms，
  断言 300ms 内跑满 3 趟且 `TravelAutoInterval()` 仍是 10s）
- 新增 `TestRunTravelNowReportCountsOnlyRealFailures`（在途 = skip，failed=0）
- 全量 go test 五个包通过

---

## v1.0.12 — 修「无畏契约拼豆专家」任务做不了 + 猫猫旅行自动派出

**来源**：用户原话「任务中心那里疑似无畏契约的那个任务没办法完成。还有要加上
自动派猫猫旅行」，随后确认「是无畏契约拼豆专家」。

### 一、无畏契约任务做不了：只翻了推荐位，没搜市场

`runValorant` 的实现是拉 `MarketExpertList`（市场推荐的**前 20 条**）按中文名
扫。这个专家 2026-10-20 上架时在推荐位上，过了推广期就掉出去了。

用真实凭证打上游核对（10-30 01:00）：

```
MarketExpertList(page_size=20, 无 keyword)
  → 20 条里没有任何「无畏契约」相关专家
MarketExpertSearch(keyword=无畏契约)
  → ex_xQHHD1u5Jkua 无畏契约拼豆专家（第一条）
```

所以任务还在、专家也还在，只是**推荐位里没有**，旧实现必然报
「市场列表（20 条）里没找到「无畏契约拼豆专家」」——用户视角就是这任务废了。

**改法**：新增 `findExpertByKeyword`，按「客户端搜索框那条路」定位专家：

1. `MarketExpertSearch` 按完整专家名搜 → 命中要求名字/职业含关键字；
2. 搜不到再按产品名（「无畏契约」）搜（专家改名也能命中）；
3. 搜索接口异常/零命中才回落推荐列表（老路径）；
4. 全都不行返回可读错误（「可能已下架」），不再抛「20 条里没找到」这种
   让人一头雾水的话。

真网核验：`findExpertByKeyword` 两个关键字都返回 `ex_xQHHD1u5Jkua`（走的是
真实 headers + 信封解析，不是手工 curl）。

### 二、猫猫旅行：一趟只做一个动作，空档全靠干等

现场（10-30 00:36）：`林文海` 的猫状态是 `idle` + `daily_limit_reached=false`，
而 `Joker` 的猫刚在 00:36 被派出去。按旧实现推演完全对得上：

- 21:00 那趟把猫派出（daily limit 打满）→ 约 00:00 到站；
- 00:36 手动「旅行巡检」：到站 → **领奖**，然后这一趟就结束了；
- 同一趟不会接着派，下一次固定时点是 09:00 → 猫在家待 8 小时。

即 `travelOne` 的设计是「一趟一个动作」，领奖和派出被拆在两趟里，而两趟之间
隔着整个固定时点间隔。

**改法**：

1. `travelClaim` 返回是否领取成功；领完立刻 `travelDepartAgain`：重查状态，
   仍是 `idle` 且当日次数没用完就**当场再派一趟**（重查是必须的——claim 只回
   `reward_credit`，判断不了当日上限）。
2. 新增常驻巡检 `StartTravelAuto`（默认 60 分钟，启动即补一趟）：与固定时点
   互补，固定时点负责「每天必跑」，巡检负责填「到了没人领 / 领完没人派」的
   空档。与余额刷新同款实现（atomic 间隔 + 独立 rearm channel，可热改）。
3. 配置 `schedule.travel_auto`（缺省 true）/ `travel_auto_minutes`（缺省 60），
   设置页可见、保存即热生效；`travel_enabled=false` 时巡检也不启动（否则
   「完全停猫猫旅行」会被巡检偷偷推翻）。
4. 任务中心顶部新增「猫猫旅行」卡片：逐账号显示猫名 / 状态（在家待发、旅途中、
   已到站待领奖）/ 可领积分，附「立刻巡检」按钮；`GET /panel/api/travel/status`
   只读，并发限 3，global/企业版直接给原因不发上游。

### 测试

- panel 新增 `expert_search_test.go` 4 个：推荐位里没有但搜索命中（核心回归点）、
  宽关键字命中、搜索挂了回落列表、两处都没有返回 nil。
- scheduler 新增：`StartTravelAuto` 启动即跑 + 周期重复 + 热改 0 停止、
  interval=0 不启动、`TravelHours` 返回副本；状态机表新增两档
  「领奖后立刻再派出」「当日已派满不补派」。
- 全量 `go test ./internal/panel ./internal/scheduler ./internal/gwapi
  ./internal/upstream ./cmd/wbone` 通过。

---

## v1.0.11 — 修 issue #1「后台服务意外退出、无法切回账号1」

**来源**：[issue #1](https://github.com/3155498108/workbuddy-one/issues/1)（外部用户报的）

> 当前登录账号1的情况下，切换账号2。2个账号都显示正在使用，无法切换回账号1，
> 没有切换账号的按钮。重新打开软件，提示后台服务意外退出，重启电脑无效。
> 只有我重新在 WorkBuddy 客户端手动退出账号2、重新登录账号1之后，账号2 才会
> 出现切换账号的按钮。现在问题是，可以切换，无法切回。

**现场（两条独立的故障，症状连在一起）**

1. `auth/` 目录里同时存在两条受管线路，各指向不同账号
   （`workbuddy-desktop.info` = B，`workbuddy-desktop-v2.info` = A）
2. 界面把 active 的账号按钮禁用并写「正在使用」→ 两个都 active 就等于两个都点不动

**根因一：`switchTo` 只覆盖「目标账号有快照的线路」**

从 A 切到 B 时，只把 B 有的那条线路写成 B；A 独有的 `-v2` 线路原地不动，仍指向 A。
而 `accounts()` 用 `map[uid]` 收集活跃线路，**任一线路命中就把该账号标 active**，
于是 A、B 同时「正在使用」。

**根因二：切换前置检查用同一套错误口径**

`doSwitch` 遍历所有线路，只要有一条写着目标 uid 就返回「当前已经在这个账号上，
无需切换」。残留线路正好让 A 命中 —— 用户点「切回账号1」永远得到这句话，
只能去客户端手动退出登录。这就是「可以切换，无法切回」。

**根因三：「后台服务意外退出」是端口冲突**

UI 与网关共用同一个 HTTP server（`decorate` 挂在网关路由上），端口被占时
`ListenAndServe` 直接返回 bind 错误 → 主循环弹框 + `shutdown()`。
旧逻辑在启动前 `portFree()` 检查失败就 `return`，用户只看到一个没有信息量的框，
不知道该关谁；占用者往往开机自启、比管家更早起，所以重启电脑也无效。

**改了什么**

- `activeLine()`：当前账号只认主客户端线路（`workbuddy-desktop`），没有主线路才
  退回其它受管线路（按文件名排序取第一条，结果稳定）。`accounts()` 与
  `sameAccount()` 共用这一个口径，界面显示和切换判定不会再打架。
- `switchTo()`：目标账号没有快照的线路，切完后**挪进 `backup/`** 而不是留在原地。
  挪而不删——国内版 + 国际版并存是合法场景，删了会丢登录态；代价是那条线路的
  客户端要重登一次，比整个切换界面卡死好。
- `sameAccount()`：切换前置检查改用权威口径，目标不是主线路上的账号就真的切。
- `ensurePort()`：端口被占自动往后顺延最多 9 个，并通过 `WB2A_LISTEN` 覆盖
  （不改用户 `config.json`）。**只换端口号，保留原主机部分**——用户写 `:7863`
  是有意开放局域网，不能悄悄收回回环。
- `explainGwErr()`：网关英文错误翻成能照着做的中文（端口占用 / 配置坏了 /
  没写权限），原文一并保留。
- 页面顶部黄条显示 `listen_note`，提醒「API 地址跟着变」。

**验证**

- 新增 4 个单元测试：`TestTwoLinesMakeTwoActive`（双活）、
  `TestSwitchGuardUsesAuthoritativeLine`（切不回去）、`TestSwitchClearsForeignLines`
  （切后不留残留）、`TestEnsurePortKeepsFree/MovesWhenBusy/KeepsHost`、
  `TestExplainGwErr`。全量 `go test`（wbone/panel/gwapi/scheduler/pool）通过。
- 实机 e2e（隔离沙箱，独立端口）：先占住 `127.0.0.1:17860`，再启动 exe →
  `state.port=17861`、`listen_note` 正确；两条线路指向不同账号时 `active=1`；
  点切换到 A → `active=1` 且变成 A，`backup/` 留下两条切前备份。
- 修复前的同一脚本：`switch` 返回「当前已经在这个账号上，无需切换」——精确复现 issue。

---

## v1.0.3 — 加自动更新

**来源**：直接提需求「能不能加个更新功能，给软件」。

**做了什么**

- 侧栏底部一条版本行，有新版变蓝显示 `v1.0.3 → v1.0.4`
- `POST /accounts/api/update/check` 查 GitHub Release，`/apply` 下载 zip → 解压 → 替换 exe → 重启
- 启动 6 秒后静默检查，24 小时最多一次

**四个关键决策**（都是踩过坑才这么定的）

1. 只查不自动装——替换必然重启，切号时被打断不可接受
2. 装 zip 不装裸 exe——zip 每条记录带 CRC，解压即完整性校验；取出后再验 PE 头 `MZ`
3. 改名替换而非覆盖——Windows 上运行中的 exe 可改名不可覆盖
4. 接棒要等端口——旧进程退出后最后几百毫秒端口还占着，新版本直接起会因「端口被占用」自杀

**顺带修掉的自检缺陷（重要）**

`ownInstance()` 原来打 `/accounts/api/state`，该接口要扫对话数据库，客户端锁库时卡几秒，700ms 超时必踩空 → 把「自己」认成「别的程序」→ 空等 20 秒后弹框退出。新增 `GET /accounts/api/ping`（纯内存）专供自检，且 `waitReady` 超时不再致命。

> 这个缺陷当时被修掉了，但它的同类问题在 v1.0.10 里以另一种形式重新出现。

---

## v1.0.4 — 签到 401 不再「假装成功」

**来源**：用户点签到，弹出「签到完成（upstream client (http 401): <html>... openresty/apisix）」。看着像成功，其实一次都没签上，之后每次点都是同一坨 HTML。

**定位**（两个账号对照，同域名同路径）

- `6c19d937`：余额 3493/5419 正常，签到 200
- `c1b5a10a`：余额与签到全部 401，refresh 返回 `12153: refresh token is invalid`

即该账号登录态已被上游整体作废，只能重登。软件侧有三个问题要修：

**改了什么**

1. **401 被误判为「只换号不罚」**——网关 401（HTML、无业务信封）落到通用 4xx 兜底，死号留在池内反复被选中，界面上 `credits` 还是旧值、`disabled=false`，完全看不出已经废了。→ `Classify` 增判：401 且无业务信封归 `ErrSessionDead`（带业务信封的 401 走向不变，12153 仍走 marker 层）
2. **401 没有自愈路径**——access token 被别处刷新轮换掉、而 refresh 还活着很常见，此时刷一次再重试就恢复。→ 增加「401 → RefreshToken → 落盘 → 重试一次」。刷新失败时返回**刷新的错误**（12153 直指「只能重登」，比抛一坨 401 HTML 有用）。刻意只重试一次，反复刷新只会在上游风控上刷次数
3. **界面把失败报成成功**——按 `checkin_done` 分流，`true` 才说「签到完成」，`false` 走红色「签到未完成：<原因>」。且手动签到**不**调 `Pool.NoteSessionDead`——人在看结果，不该产生「连点三次即禁用」的终态副作用

---

## v1.0.5 — 自动更新加「自动安装」开关

**来源**：「给软件加个自动更新功能」。查/提示/一键装在 v1.0.3 就有了，缺的是「完全不用管」那一档。

**做了什么**

- 侧栏版本行下加「自动安装」勾选（`update_auto_apply`，默认关）
- 勾上后每天静默检查一旦查到新版本，直接下载 + 替换 + 重启
- 把「下载 + 替换」从 HTTP handler 抽成 `beginApply()`，手动装和自动装共用一条路径

**默认关的理由**：替换必然重启管家，正在切号时被打断很难受，所以「要不要重启」交给用户决定。另外「只关检查」是无效组合（永远查不到就不会装），接口里强制清掉 `update_check_off`。

**实测**（本地假更新源）

```
00:45:47 发现新版本 v9.9.9（当前 v1.0.4）
00:45:47 自动安装已开启，开始下载
00:45:50 已更新到 v9.9.9，交给新版本接棒
00:45:51 已启动        ← 新进程接管，全程无人工干预
```

> 这个开关活了一天。v1.0.7 把它删了——见下文。

---

## v1.0.6 — 修「从 1.0.3 起就更新不了」

**来源**：用户报两个错误，其实是两个独立 bug：

```
更新失败: 下载中断: context deadline exceeded (Client.Timeout ... while reading body)
更新失败: 安装包里没有 WorkBuddyOne.exe
```

**根因 1：下载复用了查版本的 client**

`http.Client.Timeout` 计的是**整个请求含读完 body**。查版本 20 秒足够，但 4 MB 的包在慢网/代理下要几十秒，于是稳定超时。

→ 下载走独立 client：不设总时长，只盯「连续 25 秒没有新字节」（`stallGuard`）；断线带 `Range` 续传，最多 3 轮；字节数对不上整轮重下，避免半包以「安装包里没有 exe」的形式暴露。

**根因 2：`path.Base` 只认 `/`**

旧版 Windows 自带压缩工具（`Compress-Archive`）用 `\` 当 zip 条目分隔符。包完全正常，却被判成「安装包里没有 WorkBuddyOne.exe」。

→ 先归一化分隔符 + 大小写不敏感；包里只有一个 exe 时兜底采用；报错时列出包内实际条目。

**顺带**：下载进度上报（`got_bytes`），按钮上显示百分比；apply 期间前端单独轮询，避免慢网下只看到「下载中…」以为卡死。

---

## v1.0.7 — 403 限流 + 更新改全自动

**来源**：「点击检查更新显示『检查失败：更新源返回 403 …API rate limit exceeded for 202.214.238.59』」，同时要求「自动安装按钮就不要显示出来了，直接自动安装就行」。

**根因**：匿名调用 `api.github.com` 是**按 IP 每小时 60 次**，多查几次就用完了。不是网络问题。

**改了什么**

1. **查版本改走零配额路径**——读 `github.com/<repo>/releases/latest` 的 302 `Location` 拿 tag，再按固定命名规则拼下载地址。全程不碰 API，配额问题消失。代理把 302 拆成 200 时，从正文里再找一次 tag。API 仅在自定义 `update_feed` 或零配额路径失手时兜底，那时若仍 403，给的是「等一小时」或「配 `update_token`」的中文提示
2. **移除「自动安装」开关，固定全自动**——v1.0.5 的开关默认关，结果大部分人永远不勾、永远停在老版本，而老版本的更新本身是坏的，**死循环**。现在查到就装、装完自己重启，界面上不再有勾选（`update_auto_apply` / `update_check_off` 一并废弃）
3. **检查时间只在「确实没有新版本」时记录**——原先查到更新就记，导致装失败（下载断了、进程被杀）后要空等 24 小时才重试

**验证**：真实网络走零配额路径拿到 v1.0.6，拼出的资产地址 HEAD 302 有效；本地假源 e2e 验证「启动后不点任何按钮」自动完成 检查→下载→换 exe→接棒→清理备份。

---

## v1.0.8 — 修「更新后窗口关了就不启动」+ 国内多源

**来源**：「更新完他真的会自动重启吗，好像都是他关闭就不启动了」，追加「要保证国内网络能正常下载」。

**现场**（读用户本机 `data/app.log`，不用猜）

```
11:24:02 已下载 v1.0.7 安装包并取出程序
11:24:04 自动更新失败：无法移动当前程序：rename ... WorkBuddyOne.exe
         → WorkBuddyOne.exe.old: Access is denied
11:24:04 窗口已关闭，退出
```

**更新一次都没成功过**，全卡在换文件那一步。根因两个，互相放大：

1. **备份名固定 `.old`，撞上 delete-pending**——上一次更新把运行中的 exe 改名成 `.old` 并删除后，这个名字进入 delete-pending（进程映像还被引用）：目录里看不见它，但既不能创建也不能当替换目标。于是下次 `os.Rename` 直接 Access is denied。→ 改成 `<exe>.old-<pid>-<序号>`，永不重名；清理用通配符覆盖新旧两种
2. **顺序反了**——原先先 Kill 浏览器再换文件。一失败窗口已经没了，watcher 触发 `shutdown()` 把进程也带走，新版本根本没被启动过。这就是「关掉就不启动」。→ 改成「先换文件 + 拉起新进程，成功了才关窗口」；失败时窗口原样留着

**国内下载**：实测 v1.0.8 资产直连返回 `code=000`（完全不通），两个镜像 206 约 330 KB/s。→ 多源自动切换：`prefs.update_mirror` → 直连 → 镜像（`gh-proxy.com` 666KB/s → `ghfast.top` 416KB/s → `ghproxy.net` 92KB/s），换源时删残包，成功后回写偏好。失效的 `github.moeyy.xyz` 已移除。

**前端**：不再在 apply 返回后立刻换「正在重启」的假页面，改可移除遮罩并继续轮询；`error` 显示成红色一行（以前失败时界面上什么都不显示，用户只能干等）。

---

## v1.0.9 — 登录态寿命显示 + 自动同步被轮换的 token

**来源**：「我切换账号还是会要登录，是不是太久没登录了？有没有办法保存更久，或者至少提示多久会掉登录」，补充「我刚才切的是林文海，本来不行的所以要登录」。

**先查事实，不猜**：读客户端 `auth\workbuddy-desktop.info` 发现三个明文时间戳——`expiresAt`（access，约 28 天）、`refreshExpiresAt`（refresh，30 天滚动）、`lastRefreshTime`。当前两个账号都是当天续期、剩 30 天，**所以不是「太久没登录」**。

**真因：refresh token 是一次性轮换的**

对比 `backup/` 里 8 份历史备份，refreshToken 密文 8 份全不同——每续期一次就换新的、旧的随即作废。而客户端只把新 token 写进「活动」的 `.info`，不写我们的 `profiles/` 快照。

于是：10-22 切走时存下的 token，到 10-24 切回来已被客户端换掉过，上游拒绝 → 清会话 → 弹登录页。客户端日志能对上：`04:02:43 sync_pull_failed 401` → `04:02:44 currentSessionSubjectUidChanged next=<empty>` → `04:02:52` 开始轮询 auth token。

**改了什么**

1. **后台同步快照**（真正解决「保存更久」）：每 3 分钟 + 启动时 + 切号后 8/40 秒，把活动 `.info` 同步进对应账号快照。判据用 `refreshExpiresAt` **只在新于快照时才覆盖**——绝不拿失效凭证冲掉有效快照（活动文件正处于登录页、无凭证时直接跳过）
2. **界面显示寿命**：账号卡片加「登录态还剩 N 天」（≤7 天黄、过期红），副行「X 天前续期」（这才是真实倒计时起点，因为轮换看的是最后使用时间）；切号提示里也带上「N 天前续期，还剩 M 天」

**要说清的局限**

- 软件解不开客户端加密的 token，**无法替停用账号续期**。只有当前账号在保鲜，所以仍需每 2~3 周切过去打开一次
- 换号必须走本程序；在客户端里手动登出会直接覆盖 `.info`，被切走的号永久丢

**坑**：整数除法把「-1 小时」算成「还剩 0 天」（`int(d.Hours()/24)` 向零截断），改成先判 `d <= 0`。

---

## v1.0.10 — 修「第一次启动闪退，第二次才行」

**来源**：「为什么我第一次启动他会自己闪退呢，第二次启动才能行」。

**现场**：`data/app.log` 里失败模式长得一模一样——启动 → 1 秒后「窗口已显示」→ 3 秒后「窗口已关闭，退出」→ 隔 2~11 秒再启动就正常。10-24 一天出现六次（00:24 / 00:52 / 08:53 / 11:26 / 12:01 / 12:22），不是偶发。

**决定性证据**：对比失败与成功那几次留下的 Edge 配置目录 `data/browser-<pid>`

| | 失败（5132/54600/37316） | 成功（40608/55572） |
|---|---|---|
| 体积 | 14~19 MB | 39~130 MB |
| journal | `first_party_sets.db-journal`、`DIPS-wal` 都在 | 干净 |
| `Local State`（正常退出才写） | **没有** | 有 |
| 组件 | 缺 Crashpad、缺 FirstLaunchAfterInstallation | 齐全 |

journal 残留 + 没有 `Local State` = **被强杀**。而代码里唯一 kill 浏览器的是 `shutdown()`，唯一触发路径是 ticker 里 `!pidAlive(browser.Process.Pid)`。

**根因**：窗口是 Edge `--app` 模式拉起的。Edge **首次初始化一个全新的 user-data-dir 时会把自己 relaunch 一次**（旧主进程退出、新进程接管窗口）。于是 `cmd.Start()` 拿到的那个 pid 必然变成「已退出」，而窗口好端端在那儿。管家判定「用户把窗口关了」，亲手杀掉了还开着的窗口。第二次点能好，是因为那时 profile 已初始化完，Edge 不再 relaunch。

**改了什么**

1. **三重判据**，任一成立即认为窗口还在：主进程 `pidAlive` / `QueryInformationJobObject(JobObjectBasicAccountingInformation).ActiveProcesses > 1`（relaunch 出来的新进程在接管）/ 页面 20 秒内发过心跳（每 3 秒一次 `POST /accounts/api/ping`）。三条全落空才退出——宁可晚几秒收摊，也不误杀
2. 启动宽限 10 秒 + 判死前连查 3 次（间隔 400ms）
3. `killBrowser()` 走 `TerminateJobObject`（relaunch 出的新进程也在 Job 里，只 Kill 旧 pid 会留孤儿窗口）
4. **副作用补丁**：靠心跳判定后，关窗管家会多活约 20 秒，这期间再点图标会撞「已有实例」然后点了没反应。→ `POST /accounts/api/focus` 发现窗口真没了就主动退出让位；新进程 `focusExisting()` 失败后不再立刻 return，而是等端口释放（最多 30 秒）接着启动。实测关窗 0.4 秒后双击，**2 秒窗口出来**
5. 日志记录「窗口进程已拉起：pid=%d」；心跳救回只记一次，不刷屏

**验证**：新增 `window_test.go` 7 个用例（含真建 Job、真塞两个活进程，验证 48 字节 Win32 结构体布局没错）；e2e 杀主进程留子进程，管家没自杀、靠心跳撑到过期才退；关窗 0.4 秒后双击，让位 + 接管 + 2 秒出窗。

---

## 附：两天里踩到的环境坑（对后续开发有用）

| 坑 | 现象 | 应对 |
|---|---|---|
| bash 里访问 127.0.0.1 | 返回 502（被 `HTTP_PROXY` 拦） | `curl --noproxy '*'` |
| GOCACHE 默认目录 | 被安全策略拦住不写 | `export GOCACHE=E:/workbuddyzz/.gocache` |
| 本机无 `zip` 命令 | 打包失败 | 用 Python `zipfile` |
| `rm -rf` 目录 | 被 safe-delete 拦（trash-failed） | 先 taskkill 占用的进程 |
| `tasklist` 输出 | GBK 编码，Python `text=True` 会崩 | `capture_output=True` 后 `.decode("gbk","replace")` |
| Bash 工具结束 | 会收走 GUI 子进程 | 长驻测试改用 PowerShell |
| PS 5.1 读 UTF-8 无 BOM 中文脚本 | 报「字符串缺少终止符」 | 诊断脚本写纯 ASCII |
| 改了 Go 代码只跑 `go build ./...` | e2e 用的还是旧二进制 | e2e 前跑完整 build，再 `grep -a "新文案" exe` 确认 |

---

*最后更新：2026-10-24*
