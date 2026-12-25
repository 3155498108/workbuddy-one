package main

import "syscall"

// setpgidTo 把子进程放进指定的已有进程组（测试用）。
func setpgidTo(pgid int) *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pgid: pgid}
}
