// job.go 让界面窗口跟着管家一起消失（macOS 版）。
//
// Windows 版靠 Job Object 把 Edge 整个进程树绑在管家身上；macOS 没有 Job，
// 等价手段是进程组：用 Setpgid 把 Chrome/Edge 拉进以它为首的新进程组，
//
//   - 判活：主 pid 还活着，或进程组里还有别的进程（Chrome 的渲染/GPU 子进程）；
//   - 收尸：kill(-pgid, SIGTERM→SIGKILL) 一次带走整组，不留孤儿窗口。
//
// 另外按「本次启动专属的 --user-data-dir」兜底 pkill 一次：万一 Chrome 把自己
// relaunch 到了新会话/新进程组，它命令行里仍带着这个唯一目录名，跑不掉。
// 实测被 SIGTERM 的 Chrome 偶尔会带 `--restart` 自拉起（新进程组），所以收尸
// 不是一次性动作：静默 500ms 内没有新进程才算干净。
package main

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// browserPGID 是界面窗口所在进程组的 id（Setpgid 后等于拉起时的 pid）。
// 0 表示还没拉起窗口。
var browserPGID int

// startBrowser 起浏览器进程并把它放进独立进程组。
// 调用方负责在成功后把 cmd 记进 browser、设置 winBootAt 等状态。
func startBrowser(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	browserPGID = cmd.Process.Pid
	return nil
}

// groupActiveCount 返回窗口进程组里还活着的进程数；第二个返回值表示这次
// 查询是否可信（没拉起过窗口 / pgrep 不可用时为 false）。
//
// pgrep -g 在 macOS 上是「按进程组过滤」；没有匹配时退出码为 1，这是合法的
// 「0 个进程」而不是查询失败。
func groupActiveCount() (int, bool) {
	if browserPGID <= 0 {
		return 0, false
	}
	out, err := exec.Command("pgrep", "-g", strconv.Itoa(browserPGID)).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return 0, true
		}
		return 0, false
	}
	n := 0
	for _, ln := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(ln) != "" {
			n++
		}
	}
	return n, true
}

// profilePids 返回命令行里带着本次专属 --user-data-dir 的进程 pid。
// 用 pgrep 而不是自己扫进程表：macOS 自带、零依赖，且不会匹配到别的窗口
// （目录名带本次 pid，全局唯一）。
func profilePids(pat string) []string {
	if pat == "" {
		return nil
	}
	out, err := exec.Command("pgrep", "-f", pat).Output()
	if err != nil {
		return nil
	}
	var pids []string
	for _, ln := range strings.Split(string(out), "\n") {
		if s := strings.TrimSpace(ln); s != "" {
			pids = append(pids, s)
		}
	}
	return pids
}

// killBrowser 收掉整棵浏览器进程树，并防住 Chrome 的 `--restart` 自拉起。
//
// 优先整组 SIGTERM（Chrome 能正常退出、写回 profile），短暂等待后退 SIGKILL；
// 再用本次唯一的 user-data-dir 兜底 pkill，覆盖 relaunch 到别的进程组的情况。
// 最后持续观察最多 2 秒：还有带该 profile 的进程就继续补刀，静默 500ms 才算完。
func killBrowser() {
	pgid := browserPGID
	if pgid <= 0 && browser != nil && browser.Process != nil {
		pgid = browser.Process.Pid
	}
	pat := ""
	if browserProfile != "" {
		pat = regexp.QuoteMeta("--user-data-dir=" + browserProfile)
	}
	// 注意：pkill 的 pattern 前面别加参数（macOS pkill 没有 `--` 约定），
	// 目录名里的特殊字符已用 regexp.QuoteMeta 转义。
	groupAlive := func() bool { return pgid > 0 && syscall.Kill(-pgid, 0) == nil }
	killGroup := func(sig syscall.Signal) {
		if pgid > 0 {
			_ = syscall.Kill(-pgid, sig)
		}
	}
	killProfile := func(sigName string) {
		if pat != "" {
			_ = exec.Command("pkill", "-"+sigName, "-f", pat).Run()
		}
	}

	// 1) 先礼：整组 SIGTERM + profile 兜底 TERM，给 Chrome 400ms 正常收尾。
	killGroup(syscall.SIGTERM)
	killProfile("TERM")
	for i := 0; i < 8; i++ {
		if !groupAlive() && len(profilePids(pat)) == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	// 2) 后兵：SIGKILL 整组 + profile。
	killGroup(syscall.SIGKILL)
	killProfile("KILL")

	// 3) 防 `--restart` 自拉起：最多观察 2 秒，有就再杀；连续 500ms 干净才结束。
	deadline := time.Now().Add(2 * time.Second)
	quietSince := time.Now()
	for time.Now().Before(deadline) {
		alive := false
		if groupAlive() {
			alive = true
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
		if pids := profilePids(pat); len(pids) > 0 {
			alive = true
			killProfile("KILL")
		}
		if alive {
			quietSince = time.Now()
		} else if time.Since(quietSince) >= 500*time.Millisecond {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if browser != nil && browser.Process != nil {
		_ = browser.Process.Kill()
	}
	browserPGID = 0
}
