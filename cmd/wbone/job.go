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

// killBrowser 收掉整棵浏览器进程树。
//
// 优先整组 SIGTERM（Chrome 能正常退出、写回 profile），200ms 后还在就 SIGKILL；
// 再用本次唯一的 user-data-dir 兜底 pkill，覆盖 relaunch 到别的进程组的情况。
func killBrowser() {
	pgid := browserPGID
	if pgid <= 0 && browser != nil && browser.Process != nil {
		pgid = browser.Process.Pid
	}
	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}
	if browserProfile != "" {
		// 唯一目录名只属于本次拉起的窗口，不会误伤用户自己的浏览器。
		pat := regexp.QuoteMeta("--user-data-dir=" + browserProfile)
		_ = exec.Command("pkill", "-TERM", "-f", pat).Run()
	}
	if pgid > 0 {
		for i := 0; i < 10; i++ {
			if syscall.Kill(-pgid, 0) != nil {
				break
			}
			time.Sleep(30 * time.Millisecond)
		}
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
	if browserProfile != "" {
		pat := regexp.QuoteMeta("--user-data-dir=" + browserProfile)
		_ = exec.Command("pkill", "-KILL", "-f", pat).Run()
	}
	if browser != nil && browser.Process != nil {
		_ = browser.Process.Kill()
	}
	browserPGID = 0
}
