// main.go WorkBuddy 管家（macOS 版）—— 一个进程装下两件事：
//
//  1. 账号切换：替换客户端登录态 + 重启 WorkBuddy（原 WbSwitch）
//  2. API 面板：workbuddy2api 网关与它的管理面板（internal/gwapi）
//
// 关键点：两者跑在同一个 http.Server、同一个端口上，所以面板不需要 iframe 跨源，
// 也不会出现「两个程序、两个窗口、两个端口」的割裂感。
//
// macOS 版相对 Windows 版的移植点：
//   - 界面窗口用系统里的 Chrome / Edge 以 --app 模式拉起，进程放进独立进程组；
//   - 窗口存活用「主进程 + 进程组人数 + 页面心跳」三重判据（同 Windows 思路）；
//   - 配置/快照放 ~/Library/Application Support/WorkBuddyOne（在 .app 里运行时）；
//   - 客户端路径 / 登录态目录 / 进程控制 / SQLite 访问全部换成 macOS 写法。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	_ "embed"

	"github.com/linguo2625469/workbuddy2api-panel/internal/gwapi"
)

const (
	appTitle   = "WorkBuddy 管家"
	appVersion = "1.0.18"
)

// browserCandidates 是 macOS 上可用的 Chromium 系浏览器可执行文件。
// 顺序：Chrome → Edge → Brave → Chromium（都是 --app 模式能用的）。
func browserCandidates() []string {
	home, _ := os.UserHomeDir()
	out := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
	}
	if home != "" {
		out = append(out,
			filepath.Join(home, "Applications/Google Chrome.app/Contents/MacOS/Google Chrome"),
			filepath.Join(home, "Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"),
		)
	}
	return out
}

//go:embed ui.html
var uiHTML []byte

var (
	lastSeen       atomic.Int64
	browser        *exec.Cmd
	browserProfile string
	browserAppName string // 当前窗口用哪个浏览器，用于「叫到前台」
	apiKey         string // 注入页面，供面板 iframe 自动登录
	appPort        string
	listenNote     string // 换过端口时的说明，页面顶部会提示一行
	stopAll        context.CancelFunc
	winBootAt      time.Time // 浏览器进程被拉起的时刻，用于启动宽限期
	winBeatLogged  bool      // 「靠心跳救回来」只记一次日志，别每 3 秒刷一行
)

// mustExeDir 决定配置/快照/数据放哪：
//   - 显式设了 WBONE_HOME：就用它（开发/测试用）；
//   - 在 WorkBuddyOne.app 里运行：~/Library/Application Support/WorkBuddyOne
//     （.app 包本身可能是只读的，也不该被用户数据污染）；
//   - 裸二进制：跟 Windows 版一样放二进制旁边。
func mustExeDir() string {
	if v := strings.TrimSpace(os.Getenv("WBONE_HOME")); v != "" {
		return v
	}
	exe, err := os.Executable()
	if err != nil {
		wd, _ := os.Getwd()
		return wd
	}
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" &&
		strings.HasSuffix(filepath.Dir(filepath.Dir(dir)), ".app") {
		if home, herr := os.UserHomeDir(); herr == nil && home != "" {
			return filepath.Join(home, "Library", "Application Support", "WorkBuddyOne")
		}
	}
	return dir
}

var exeDir = mustExeDir()

func baseDir() string { return exeDir }
func ensureDir(p string) {
	_ = os.MkdirAll(p, 0o755)
}

func logf(format string, args ...any) {
	p := filepath.Join(baseDir(), "data", "app.log")
	ensureDir(filepath.Dir(p))
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// ── 统一路由 ────────────────────────────────────────────────────────

// shellHTML 把 API key 注入页面：面板 iframe 带 #key= 打开后自动登录，
// 账号页也能直接调 /panel/api/overview 显示积分。
func shellHTML() []byte {
	out := bytes.Replace(uiHTML, []byte("{{API_KEY}}"), []byte(apiKey), -1)
	return bytes.Replace(out, []byte("{{VERSION}}"), []byte(appVersion), -1)
}

// decorate 在网关 handler 外层挂载统一界面："/" 是我们自己的页面，
// 其余路径（/v1/*、/panel/*、/healthz…）原样交给网关。
func decorate(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	registerAccounts(mux)
	registerUpdate(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			next.ServeHTTP(w, r)
			return
		}
		lastSeen.Store(time.Now().UnixNano())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(shellHTML())
	})
	return mux
}

// ── 配置与端口 ──────────────────────────────────────────────────────

// ensureConfig 首次运行自动落一份配置（与网关独立运行时的行为一致）。
func ensureConfig(path string) (*gwapi.Config, error) {
	cfg, err := gwapi.Load(path)
	if err == nil {
		return cfg, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if _, werr := gwapi.WriteDefault(path); werr != nil {
		return nil, fmt.Errorf("生成配置失败：%w", werr)
	}
	// 桌面版默认只监听回环：面板与接口都只在本机使用，没必要暴露到局域网。
	// 仅在「刚生成」的这一份上收紧，用户自己改过的配置一律尊重。
	if b, rerr := os.ReadFile(path); rerr == nil {
		var m map[string]any
		if json.Unmarshal(b, &m) == nil {
			if s, _ := m["listen"].(string); s == ":7863" || s == "0.0.0.0:7863" {
				m["listen"] = "127.0.0.1:7863"
				if out, e := json.MarshalIndent(m, "", "  "); e == nil {
					_ = os.WriteFile(path, out, 0o600)
				}
			}
		}
	}
	return gwapi.Load(path)
}

func listenPort(addr string) string {
	if i := strings.LastIndex(addr, ":"); i >= 0 && i < len(addr)-1 {
		return addr[i+1:]
	}
	return "7863"
}

func baseURL() string { return "http://127.0.0.1:" + appPort + "/" }

// localClient 访问本机 127.0.0.1 的专用客户端：强制不走代理。
//
// http.Client 缺省 Transport 的 Proxy 是 ProxyFromEnvironment，只要环境里存在
// HTTP_PROXY/HTTPS_PROXY（Clash、v2ray、公司代理、IDE 终端都会设），发往
// localhost 的自检请求也会被丢给代理。代理通常拒绝或拖到超时，于是
// ownInstance() 恒为 false → waitReady 撑满 20 秒 → 打印「网关启动超时」自己
// 退出，而服务其实一直在正常监听。用户看到的就是「双击没反应」。
// 浏览器那边早就加了 --no-proxy-server，这里是同一课的 Go 侧版本。
func localClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{Proxy: nil},
	}
}

// ownInstance 端口上跑的是不是我们自己（用于单实例复用窗口）。
//
// 打的是 /accounts/api/ping 而不是 /accounts/api/state：后者要扫一遍本地对话
// 数据库，WorkBuddy 客户端正锁着库时会卡好几秒，700ms 的超时必然踩空——
// 那样就会把「自己」认成「别的程序」，waitReady 空转、单实例逻辑也会走错。
// ping 只回一个身份标记，纯内存，快且稳。
func ownInstance() bool {
	resp, err := localClient(1500 * time.Millisecond).Get(baseURL() + "accounts/api/ping")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	return strings.Contains(string(body), `"app":"wbone"`)
}

func portFree(port string) bool { return portFreeOn("127.0.0.1", port) }

// portFreeOn 试绑一个具体地址，能绑上就说明这段地址空闲。
// host 传空串表示所有网卡（对应 config 里 ":7863" 那种写法）。
func portFreeOn(host, port string) bool {
	ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// ensurePort 保证有一个能监听的端口，返回最终端口与说明（说明为空表示没动）。
//
// 默认端口被别的进程占着时，网关的 ListenAndServe 直接返回 bind 错误，主循环
// 弹出「后台服务意外退出」就把程序关了。现在改成：按配置试，被占就往后顺延
// 最多 9 个端口，找到一个就换过去（并通过 WB2A_LISTEN 覆盖，不改用户的
// config.json）。这样账号页一定能打开，用户至少能看见发生了什么、能继续切号。
func ensurePort(listen string) (string, string) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		host, port = "127.0.0.1", listenPort(listen)
	}
	if portFreeOn(host, port) {
		return port, ""
	}
	base, err := strconv.Atoi(port)
	if err != nil || base <= 0 || base > 65526 {
		return port, ""
	}
	for i := 1; i <= 9; i++ {
		cand := strconv.Itoa(base + i)
		if !portFreeOn(host, cand) {
			continue
		}
		_ = os.Setenv("WB2A_LISTEN", net.JoinHostPort(host, cand))
		return cand, fmt.Sprintf("端口 %s 被占用，已改用 %s（API 地址跟着变）", port, cand)
	}
	return port, ""
}

// explainGwErr 把网关的英文错误翻成能照着做的中文。
func explainGwErr(err error) string {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "only one usage of each socket address") ||
		strings.Contains(low, "address already in use"):
		return "端口被占用了（可能还有一份管家在后台跑）。\n" +
			"解决办法：在「活动监视器」里结束所有 WorkBuddyOne 进程，再重新打开。\n\n" + msg
	case strings.Contains(low, "load config"):
		return "配置文件读不懂（config.json 可能被改坏了）。\n" +
			"解决办法：把它删掉或改名，程序会重新生成一份默认配置。\n\n" + msg
	case strings.Contains(low, "access is denied") || strings.Contains(low, "permission denied") ||
		strings.Contains(low, "operation not permitted"):
		return "没有写权限（数据目录可能是只读的，或被系统权限拦了）。\n" +
			"解决办法：检查 ~/Library/Application Support/WorkBuddyOne 的权限，" +
			"或在「系统设置 → 隐私与安全性」里放行。\n\n" + msg
	}
	return msg
}

func waitReady(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if ownInstance() {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// ── 窗口 ────────────────────────────────────────────────────────────

// openWindow 用本机 Chromium 系浏览器的 --app 模式拉起独立窗口。
//
// 每个实例用独立 profile 目录：复用同一目录时 Chrome 会把请求交给已运行的
// 旧进程，表现成「点了没反应」；退出时删除，不在磁盘上留垃圾。
// 进程用 Setpgid 放进独立进程组（见 job.go），整组判活、整组收掉。
func openWindow(url string) {
	profile := filepath.Join(baseDir(), "data", fmt.Sprintf("browser-%d", os.Getpid()))
	ensureDir(profile)
	browserProfile = profile
	for _, b := range browserCandidates() {
		if st, err := os.Stat(b); err != nil || st.IsDir() {
			continue
		}
		cmd := exec.Command(b,
			"--app="+url,
			"--user-data-dir="+profile,
			"--window-size=1180,800",
			"--no-first-run",
			"--no-default-browser-check",
			"--disable-features=Translate",
			// 关窗口即退出进程，不在后台常驻（否则管家永远等不到"窗口关闭"）。
			"--disable-background-mode",
			// 全新 profile 首次启动时，Chromium 会从系统里的默认浏览器导入扩展和书签，
			// 各自弹一次欢迎页。管家页面是纯 HTML/JS，不需要任何扩展，直接禁用。
			"--disable-extensions",
			"--disable-sync",
			// 全部请求都在本机回环上：显式关掉系统代理。
			// 有些代理软件（Clash/Surge 的 TUN 或全局模式）会把 127.0.0.1 也劫持，
			// 结果窗口打开只剩一行 "upstream connect failed"，页面脚本不执行、心跳不发。
			"--no-proxy-server",
		)
		if err := startBrowser(cmd); err == nil {
			browser = cmd
			// b = /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
			// 往上三层才是 .app 包，取「Google Chrome」当应用名。
			appDir := filepath.Dir(filepath.Dir(filepath.Dir(b)))
			browserAppName = strings.TrimSuffix(filepath.Base(appDir), ".app")
			winBootAt = time.Now()
			logf("窗口进程已拉起：pid=%d pgid=%d（%s）", cmd.Process.Pid, browserPGID, browserAppName)
			// 起个 goroutine 回收子进程：不 Wait 的话退出后会留僵尸进程，
			// kill(pid, 0) 会一直说「还活着」，窗口关闭永远检测不到。
			go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
			return
		}
	}
	// 没有可用的 Chromium 系浏览器：退回系统默认浏览器（只能靠心跳判活）。
	_ = runCmd("open", url).Start()
}

// ── macOS 系统交互 ──────────────────────────────────────────────────

// activateBrowser 把本次拉起的窗口叫到前台。
// 用 NSRunningApplication 按 pid 激活（JXA），不会误激活用户自己的 Chrome 窗口。
func activateBrowser() {
	if browser == nil || browser.Process == nil {
		return
	}
	pid := browser.Process.Pid
	js := fmt.Sprintf(`ObjC.import('AppKit');var a=$.NSRunningApplication.runningApplicationWithProcessIdentifier(%d);if(a&&!a.isNil()){a.activateWithOptions(3);}`, pid)
	_ = exec.Command("osascript", "-l", "JavaScript", "-e", js).Run()
}

// ensureVisibleSelf 确认自己拉起的那个窗口还在，并尝试提到前台。
// 只看自己的浏览器进程/进程组，绝不碰用户自己的其他浏览器窗口。
func ensureVisibleSelf(tries int) bool {
	for i := 0; i < tries; i++ {
		if browserAlive() {
			activateBrowser()
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}

// msgBox 用系统弹窗告知致命错误（Finder 启动时没有终端可看日志）。
func msgBox(text string) {
	title := strings.ReplaceAll(appTitle, `"`, `\"`)
	msg := strings.ReplaceAll(text, `"`, `\"`)
	_ = exec.Command("osascript", "-e",
		fmt.Sprintf(`display alert "%s" message "%s" as critical buttons {"好"} default button 1`, title, msg),
	).Run()
}

var shutdownOnce sync.Once

func shutdown() {
	// 退出可能同时从 API（/accounts/api/quit）、主循环（窗口关闭/网关退出）触发；
	// sync.Once 保证只清理一次，后到的调用方会等这次清理跑完。
	shutdownOnce.Do(func() {
		if stopAll != nil {
			stopAll()
		}
		// 只结束自己拉起的那个浏览器进程树（整组 + 本次专属 profile 兜底）。
		killBrowser()
		// 等主进程真正退出再删 profile：Chromium 收尾阶段还会往里写文件，
		// 删早了会留下删了一半的目录（Windows 版靠 Job 立即杀干净，没这个问题）。
		for i := 0; i < 25; i++ {
			if browser == nil || browser.Process == nil || !pidAlive(browser.Process.Pid) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(150 * time.Millisecond)
		if browserProfile != "" {
			for i := 0; i < 5; i++ {
				if os.RemoveAll(browserProfile) == nil {
					break
				}
				time.Sleep(150 * time.Millisecond)
			}
		}
		os.Exit(0)
	})
}

// focusExisting 让已经在跑的那个实例把自己的窗口叫到前台。
//
// 为什么不让新进程自己去找窗口：只有宿主知道自己拉起了哪个浏览器进程，
// 新进程手上没有这个信息，只能按标题猜——而标题会撞车。
func focusExisting() bool {
	cli := localClient(3 * time.Second)
	req, err := http.NewRequest(http.MethodPost, baseURL()+"accounts/api/focus", nil)
	if err != nil {
		return false
	}
	resp, err := cli.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var out struct {
		Found bool `json:"found"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out.Found
}

// waitInstanceGone 等既有实例让出端口（它正在关窗口的收尾阶段，最多三十秒）。
//
// 用 portFree 而不是 ownInstance 轮询：后者每次要发一次 HTTP、超时 1.5 秒，
// 这个循环会慢得没法用。
func waitInstanceGone(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if portFree(appPort) {
			// 连查两次，避免对方的监听套接字还没彻底关闭就抢着 bind。
			time.Sleep(120 * time.Millisecond)
			if portFree(appPort) {
				return true
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// ── 启动 ────────────────────────────────────────────────────────────

// cleanStaleBrowserProfiles 清理上次异常退出残留的浏览器临时目录。
//
// 每个实例用 data/browser-<pid> 当浏览器的 user-data-dir，正常退出会删掉；
// 被强杀时残留，而 Chromium 会往里写几百 MB 缓存，久了很占地方。
// 只删一小时前的（正在跑的这个按定义还很新），删不掉就跳过。
func cleanStaleBrowserProfiles() {
	root := filepath.Join(baseDir(), "data")
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-time.Hour)
	n := 0
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "browser-") {
			continue
		}
		// 目录名带属主 pid：属主已不在的目录是上次异常退出（被强杀/崩溃）留下的，
		// 不用等一小时，立刻清掉。pid 被复用成别的活进程时退回按时间判断。
		ownerAlive := true
		if pid, perr := strconv.Atoi(strings.TrimPrefix(e.Name(), "browser-")); perr == nil {
			ownerAlive = pidAlive(pid)
		}
		info, ierr := e.Info()
		if ierr != nil || (ownerAlive && info.ModTime().After(cutoff)) {
			continue
		}
		if os.RemoveAll(filepath.Join(root, e.Name())) == nil {
			n++
		}
	}
	if n > 0 {
		logf("清理了 %d 个残留的浏览器临时目录", n)
	}
}

// migrateFlat 把旧版扁平档案（profiles/<uid>.info）搬进目录结构。
func migrateFlat() {
	entries, err := os.ReadDir(profilesDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".info") {
			continue
		}
		uid := strings.TrimSuffix(e.Name(), ".info")
		ensureDir(profileDir(uid))
		_ = copyFileAtomic(filepath.Join(profilesDir(), e.Name()), snapPath(uid, "workbuddy-desktop"))
		_ = os.Remove(filepath.Join(profilesDir(), e.Name()))
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		uid := strings.TrimSuffix(e.Name(), ".json")
		ensureDir(profileDir(uid))
		_ = copyFileAtomic(filepath.Join(profilesDir(), e.Name()), metaPath(uid))
		_ = os.Remove(filepath.Join(profilesDir(), e.Name()))
	}
}

func main() {
	// AppKit 要求事件循环跑在进程主线程上：主 goroutine 锁住主线程跑 Cocoa
	// （Dock 图标、菜单栏、Dock 点击/重复打开时的唤出事件），启动和主循环放子 goroutine。
	runtime.LockOSThread()
	go runApp()
	runCocoaApp()
}

func runApp() {
	ensureDir(profilesDir())
	ensureDir(backupDir())
	ensureDir(filepath.Join(baseDir(), "data"))
	// GUI 从 Finder / LaunchServices 启动时工作目录是 "/"（只读文件系统），
	// 而网关默认配置里的 ./auths、./data/state.json、data/usage.json 等都是相对
	// 路径——面板「添加账号」会报 `mkdir ./auths: read-only file system`。
	// 对齐 Windows 版「exe 同目录即工作目录」的语义：切到数据目录再启动。
	if err := os.Chdir(baseDir()); err != nil {
		logf("切换工作目录到 %s 失败：%v", baseDir(), err)
	}
	cleanStaleBrowserProfiles()
	migrateFlat()

	cfgPath := filepath.Join(baseDir(), "config.json")
	cfg, err := ensureConfig(cfgPath)
	if err != nil {
		logf("配置加载失败：%v", err)
		msgBox("配置文件读取失败：\n" + err.Error())
		return
	}
	apiKey = cfg.APIKey
	appPort = listenPort(cfg.Listen)

	// 更新接棒：这个进程是老版本拉起的新版本，而老版本可能还在退出路上、
	// 端口没释放。必须先等它让出来——否则下面的 ownInstance() 会把「正在
	// 退出的老版本」当成活着的实例，新进程直接退出，用户看到的就是
	// 「更新完打不开了」。这是自动更新最容易踩的坑。
	handoffWait()

	// 老版本留下的 WorkBuddyOne.old-* 在这里删；旧进程可能还没退干净，
	// 删不掉就过一会儿再试，失败的留着不影响使用。
	go cleanupOldExe()

	// 单实例：已有管家在跑，就把那个窗口叫到前台，不重复占端口。
	//
	// 这里绝不能再 openWindow：本进程紧接着就退出了，新开出来的浏览器窗口
	// 没有任何进程接管（它的父进程已经没了），于是变成一个关不掉的孤儿窗口。
	// 用户看到的就是"莫名多出一个浏览器页面，关也关不掉"。
	if ownInstance() {
		logf("已有实例运行在 %s，唤出既有窗口", baseURL())
		if !focusExisting() {
			// 对方没有窗口——多半是用户刚把窗口关掉，它还在等心跳过期（最多
			// 二十秒）才收摊。这时候直接退出，用户会觉得「点了没反应」。它会
			// 收到唤出请求后主动退出，这里等它让出端口就接着启动。等不到说明
			// 对方其实活得好好的，那就安静退出，绝不抢跑。
			if !waitInstanceGone(30 * time.Second) {
				logf("既有实例未返回窗口、也没退出，放弃启动")
				return
			}
			logf("既有实例已退出，由本进程继续启动")
		} else {
			return
		}
	}
	// 端口被占不再直接退出：换一个能用的端口继续起，账号页至少能打开。
	if p, note := ensurePort(cfg.Listen); note != "" {
		appPort = p
		listenNote = note
		logf("%s", note)
	}

	ctx, cancel := context.WithCancel(context.Background())
	stopAll = cancel
	gwErr := make(chan error, 1)
	go func() {
		gwErr <- gwapi.Run(ctx, cfgPath, decorate)
	}()

	lastSeen.Store(time.Now().UnixNano())
	if !waitReady(20 * time.Second) {
		// 只是「没等到就绪」，不是致命错误：网关真正的启动失败会从 gwErr 回来，
		// 那时才该退出。这里照常开窗——服务可能只是初始化慢（比如客户端正锁着
		// 对话数据库），页面自己会重试。
		logf("等待网关就绪超时（继续启动，服务可能仍在初始化）")
	}

	openWindow(baseURL())
	logf("已启动：%s（客户端：%s，数据目录：%s）", baseURL(), findClient(), baseDir())

	go func() {
		if ensureVisibleSelf(30) {
			logf("窗口已显示")
		} else {
			logf("警告：没有找到窗口")
		}
	}()

	// 每天最多静默查一次更新。放在窗口出来之后、延迟几秒，
	// 不跟启动抢网络和 CPU。
	go func() {
		time.Sleep(6 * time.Second)
		autoCheckOnce()
	}()

	// 登录态保活：客户端每次续期都会换一份新的 refresh token 并作废旧的，
	// 但它只写活动的 .info，不写我们的 profiles/ 快照。切号时快照里若是旧的，
	// 切过去就会被要求重新登录。所以这里持续把活动登录态同步进快照。
	go refreshSnapshotLoop()

	// 收到 SIGTERM/SIGINT（终端 kill、系统关机）时也走正常收尾，别留孤儿窗口。
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		logf("收到退出信号，收尾退出")
		shutdown()
	}()

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-gwErr:
			if err != nil {
				logf("网关退出：%v", err)
				msgBox("后台服务意外退出：\n" + explainGwErr(err))
			} else {
				logf("网关已停止，退出")
			}
			shutdown()
		case <-ticker.C:
			// 优先看浏览器进程：窗口关掉 → 进程退出 → 管家跟着退，不留后台。
			// 不能只靠心跳：页面若因代理/证书/网络策略加载失败，脚本根本不执行，
			// 心跳永远不来，程序会在 150 秒后自行消失（用户只会看到"点了没反应"）。
			if browser != nil && browser.Process != nil {
				if browserWindowGone() {
					logf("窗口已关闭，退出")
					shutdown()
				}
				continue
			}
			// 兜底（用系统默认浏览器打开时拿不到进程）：靠页面心跳。
			if time.Since(time.Unix(0, lastSeen.Load())) > 150*time.Second {
				logf("页面已关闭，退出")
				shutdown()
			}
		}
	}
}

// pidAlive 判断进程是否还活着（kill 0）。
// 本程序拉起的子进程有 Wait goroutine 回收，退出后这里会变成 false。
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// ── 窗口存活判定 ──────────────────────────────────────────────────────
//
// 这一段修的是「第一次启动闪退、第二次才行」（Windows 版 Edge 自我 relaunch 的
// 老问题，macOS 的 Chrome 也可能在首次初始化全新 user-data-dir 时重新拉起）。
// 只按 cmd.Start() 拿到的那个 pid 判活，主进程一退出就会把还开着的窗口
// 连整组一起杀掉。
//
// 现在三重判据，任意一条说明窗口还在就不退出：
//  1. 当初拉起的主进程还活着；
//  2. 主进程没了，但进程组里还有别的进程（渲染/GPU 子进程）；
//  3. 以上都不成立，但页面最近还在发心跳 —— JS 在跑，窗口就是活的。
// 宁可晚退几秒，也不能误杀。

const (
	// 刚拉起的这十秒里浏览器可能还在初始化、自我重启，不做死亡判定。
	browserGrace = 10 * time.Second
	// 页面心跳保鲜期：ui.html 每 3 秒 POST 一次 /accounts/api/ping。
	browserHeartbeatFresh = 20 * time.Second
)

// jobLiveness 是「进程组里的进程数能否说明窗口还在」的判定核心，独立出来便于测试。
func jobLiveness(active int, known bool) bool {
	// 只剩一个成员时主进程已经退了（可能只剩 crashpad-handler 收尾），不算活；
	// 两个以上（新主进程 + 渲染 + GPU…）才说明窗口有人接管。
	return known && active > 1
}

// browserAlive 判断我们拉起的浏览器是否还在跑。
func browserAlive() bool {
	if browser != nil && browser.Process != nil && pidAlive(browser.Process.Pid) {
		return true
	}
	n, known := groupActiveCount()
	return jobLiveness(n, known)
}

// browserWindowGone 判断窗口是不是真的没了。只有它返回 true 才该退出。
func browserWindowGone() bool {
	if time.Since(winBootAt) < browserGrace {
		return false
	}
	// 连查 3 次、间隔 400ms：单次查询的瞬时失败不能当成窗口关闭。
	// 用户真关窗时多花这 0.8 秒，完全无感。
	for i := 0; i < 3; i++ {
		if i > 0 {
			time.Sleep(400 * time.Millisecond)
		}
		if browserAlive() {
			return false
		}
	}
	// 最后一道保险：页面还在发心跳，说明 JS 在跑、窗口没关。
	if age := time.Since(time.Unix(0, lastSeen.Load())); age < browserHeartbeatFresh {
		if !winBeatLogged {
			winBeatLogged = true
			logf("窗口主进程已退出，但页面 %v 前仍有心跳，判定窗口仍在（浏览器自我重启）",
				age.Round(time.Second))
		}
		return false
	}
	winBeatLogged = false
	return true
}
