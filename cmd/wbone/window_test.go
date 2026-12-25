// window_test.go 覆盖「窗口活着还是死了」的判定（macOS 进程组版）。
//
// 这套判定的存在理由：只按 cmd.Start() 拿到的那个 pid 判活，会在 Chromium
// 首次初始化新 user-data-dir 自我 relaunch 时误判为「窗口已关闭」，随手把
// 还开着的窗口 kill 掉——用户看到的就是「第一次启动闪退，第二次才好」。
package main

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestMain 提供一个「长命子进程」入口：进程组计数必须用真进程验证。
func TestMain(m *testing.M) {
	if os.Getenv("WBONE_JOB_HELPER") == "1" {
		time.Sleep(20 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// helperCmd 构造一个会活 20 秒的测试子进程命令（尚未启动）。
func helperCmd() *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=NoSuchTestRunsHere")
	cmd.Env = append(os.Environ(), "WBONE_JOB_HELPER=1")
	return cmd
}

// spawnHelper 起一个会活 20 秒的测试子进程，并放进指定进程组（模拟子进程）。
func spawnHelper(t *testing.T, joinPGID int) *exec.Cmd {
	t.Helper()
	cmd := helperCmd()
	// Setpgid+Pgid：加入已有进程组（模拟 Chrome 的渲染/GPU 子进程）。
	cmd.SysProcAttr = setpgidTo(joinPGID)
	if err := cmd.Start(); err != nil {
		t.Fatalf("起子进程失败：%v", err)
	}
	go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
	return cmd
}

// TestJobLiveness 覆盖「主进程没了之后，进程组里剩几个进程才算窗口还在」。
func TestJobLiveness(t *testing.T) {
	cases := []struct {
		name   string
		active int
		known  bool
		want   bool
	}{
		{"新主进程 + 渲染进程 → 窗口有人接管", 4, true, true},
		{"两个进程也算接管", 2, true, true},
		{"只剩一个（crashpad 收尾）→ 已经关了", 1, true, false},
		{"进程组已空 → 已经关了", 0, true, false},
		{"查不到进程组 → 不能当成活着", 5, false, false},
	}
	for _, c := range cases {
		if got := jobLiveness(c.active, c.known); got != c.want {
			t.Errorf("%s：jobLiveness(%d,%v)=%v want %v", c.name, c.active, c.known, got, c.want)
		}
	}
}

// TestGroupActiveCountReal 真的用 Setpgid 建进程组、放活进程进去，验证数得出来。
func TestGroupActiveCountReal(t *testing.T) {
	prevPGID, prevBrowser, prevProfile := browserPGID, browser, browserProfile
	browserPGID, browser, browserProfile = 0, nil, ""
	defer func() {
		killBrowser()
		browserPGID, browser, browserProfile = prevPGID, prevBrowser, prevProfile
	}()

	h1 := helperCmd()
	if err := startBrowser(h1); err != nil {
		t.Fatalf("startBrowser: %v", err)
	}
	go func(c *exec.Cmd) { _ = c.Wait() }(h1)
	browser = h1

	var n int
	var known bool
	for i := 0; i < 40; i++ {
		if n, known = groupActiveCount(); known && n >= 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !known {
		t.Fatal("进程组已建立却查不到活跃进程数")
	}
	if n < 1 {
		t.Fatalf("进程组里应有至少 1 个活进程，实际 %d", n)
	}

	// 第二个进程加入同一个进程组（模拟 Chrome 的渲染子进程）。
	_ = spawnHelper(t, browserPGID)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		n, known = groupActiveCount()
		if known && n > 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !jobLiveness(n, known) {
		t.Fatalf("进程组里有两个活进程时应判定窗口还在，实际 n=%d known=%v", n, known)
	}

	// 整组收掉后应变成 0。
	killBrowser()
	for i := 0; i < 40; i++ {
		if n, known = groupActiveCount(); known && n == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if n != 0 {
		t.Fatalf("killBrowser 后进程组应清空，实际 n=%d known=%v", n, known)
	}
}

// TestBrowserWindowGoneGrace 启动后的宽限期内一律不判死。
func TestBrowserWindowGoneGrace(t *testing.T) {
	prevBoot := winBootAt
	defer func() { winBootAt = prevBoot }()
	winBootAt = time.Now()
	if browserWindowGone() {
		t.Fatal("刚拉起 10 秒内不该判定窗口关闭（浏览器此时可能正在自我重启）")
	}
}

// TestBrowserWindowGoneMainAlive 主进程还活着时立刻返回 false，不做任何延时。
func TestBrowserWindowGoneMainAlive(t *testing.T) {
	prevBoot, prevBrowser, prevPGID := winBootAt, browser, browserPGID
	defer func() { winBootAt, browser, browserPGID = prevBoot, prevBrowser, prevPGID }()

	winBootAt = time.Now().Add(-time.Minute)
	browserPGID = 0
	browser = &exec.Cmd{Process: &os.Process{Pid: os.Getpid()}}

	start := time.Now()
	if browserWindowGone() {
		t.Fatal("主进程还活着，不该判定窗口关闭")
	}
	if el := time.Since(start); el > 500*time.Millisecond {
		t.Fatalf("主进程活着时不该走重试延时，实际耗时 %v", el)
	}
}

// TestBrowserWindowGoneWithFreshHeartbeat 主进程 pid 已退出、进程组也查不到，
// 但页面还在发心跳 → 窗口其实是活的。
func TestBrowserWindowGoneWithFreshHeartbeat(t *testing.T) {
	prevBoot, prevBrowser, prevPGID, prevSeen := winBootAt, browser, browserPGID, lastSeen.Load()
	defer func() {
		winBootAt, browser, browserPGID = prevBoot, prevBrowser, prevPGID
		lastSeen.Store(prevSeen)
	}()

	winBootAt = time.Now().Add(-time.Minute)
	browser = nil
	browserPGID = 0
	lastSeen.Store(time.Now().UnixNano())

	if browserWindowGone() {
		t.Fatal("页面 3 秒一次心跳还在刷新，不该把窗口当成关闭（这正是误杀的现场）")
	}
}

// TestBrowserWindowGoneWithoutHeartbeat 三项判据全落空，才允许退出。
func TestBrowserWindowGoneWithoutHeartbeat(t *testing.T) {
	prevBoot, prevBrowser, prevPGID, prevSeen := winBootAt, browser, browserPGID, lastSeen.Load()
	defer func() {
		winBootAt, browser, browserPGID = prevBoot, prevBrowser, prevPGID
		lastSeen.Store(prevSeen)
	}()

	winBootAt = time.Now().Add(-time.Minute)
	browser = nil
	browserPGID = 0
	lastSeen.Store(time.Now().Add(-5 * time.Minute).UnixNano())

	if !browserWindowGone() {
		t.Fatal("主进程没了、进程组查不到、心跳也停了，应当判定窗口已关闭")
	}
}

// TestKillBrowserWithoutWindow 没拉起过窗口时不能 panic，也不能误杀别的进程。
func TestKillBrowserWithoutWindow(t *testing.T) {
	prevBrowser, prevPGID, prevProfile := browser, browserPGID, browserProfile
	defer func() { browser, browserPGID, browserProfile = prevBrowser, prevPGID, prevProfile }()
	browser = nil
	browserPGID = 0
	browserProfile = ""
	killBrowser() // 什么都不该发生
}
