// sqlite_cli.go 用系统自带的 /usr/bin/sqlite3 访问对话数据库（macOS 默认路径）。
//
// 为什么走 CLI 而不是 cgo/driver：
//   - macOS 系统自带 /usr/bin/sqlite3（BSD 工具的一部分），写法与 sqlite3 官方 CLI 一致；
//   - 不需要 cgo，GOOS=darwin GOARCH=amd64/arm64 直接交叉编译再 lipo 合成通用二进制；
//   - 不往 10MB 的二进制里塞一个纯 Go SQLite 驱动。
//
// 每次操作起一个 sqlite3 子进程。归户（claimConversationsAt）把 BEGIN/UPDATE/COMMIT
// 放进同一个脚本里一次执行，所以事务语义与原来的 DLL 调用完全一致。
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type sqliteDB struct {
	path        string
	lastChanges int
}

// sqliteBin 便于测试/排障时覆盖，默认用系统的 sqlite3。
func sqliteBin() string {
	if v := strings.TrimSpace(os.Getenv("WBONE_SQLITE3")); v != "" {
		return v
	}
	if p, err := exec.LookPath("sqlite3"); err == nil {
		return p
	}
	return "/usr/bin/sqlite3"
}

func openSQLite(path string) (*sqliteDB, error) {
	bin := sqliteBin()
	if _, err := os.Stat(bin); err != nil {
		return nil, fmt.Errorf("系统没有可用的 SQLite 组件（%s）：%w", bin, err)
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("打开数据库失败：%w", err)
	}
	d := &sqliteDB{path: path}
	// 客户端可能正握着库：给足等待时间，别让同步因为一把锁直接失败。
	if _, err := d.script("PRAGMA busy_timeout = 8000;"); err != nil {
		return nil, err
	}
	return d, nil
}

// script 把一段 SQL 交给 sqlite3 执行，返回输出里的非空行。
// -bail：遇到第一条错误就停并返回非零退出码，防止半截事务被继续执行。
func (d *sqliteDB) script(sql string) ([]string, error) {
	// 每次调用都是新连接，所以 .timeout 必须跟着每条命令走（不能只在 open 时设一次）。
	cmd := exec.Command(sqliteBin(), "-bail", "-batch", "-noheader", "-list",
		"-separator", "\t", "-cmd", ".timeout 8000", d.path)
	cmd.Stdin = strings.NewReader(sql)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return splitLines(out.String()), nil
}

func splitLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimRight(ln, "\r")
		if ln != "" {
			out = append(out, ln)
		}
	}
	return out
}

// isDML 粗判一条语句是否会改行数，只有这类语句才追加 SELECT changes()。
func isDML(sql string) bool {
	s := strings.ToUpper(strings.TrimSpace(sql))
	for _, p := range []string{"INSERT", "UPDATE", "DELETE", "REPLACE"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// exec 执行 SQL。DML 语句会把改动的行数记进 lastChanges（供 changes() 读取）。
func (d *sqliteDB) exec(sql string) error {
	d.lastChanges = 0
	if isDML(sql) {
		lines, err := d.script(strings.TrimRight(sql, "; \n\t") + ";\nSELECT changes();")
		if err != nil {
			return err
		}
		if n := len(lines); n > 0 {
			d.lastChanges, _ = strconv.Atoi(strings.TrimSpace(lines[n-1]))
		}
		return nil
	}
	_, err := d.script(sql)
	return err
}

// changes 返回最近一次 exec(DML) 改动的行数。
func (d *sqliteDB) changes() int { return d.lastChanges }

// close 对 CLI 实现来说是空操作（每个子进程退出即关闭连接）。
func (d *sqliteDB) close() {}

// queryRows 执行查询并按制表符切列返回（只用于统计/测试，量很小）。
func queryRows(d *sqliteDB, sql string) ([][]string, error) {
	lines, err := d.script(sql)
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(lines))
	for _, ln := range lines {
		rows = append(rows, strings.Split(ln, "\t"))
	}
	return rows, nil
}

// atoiLine 取输出第 i 行并转成整数，越界或不是数字时返回 0。
func atoiLine(lines []string, i int) int {
	if i < 0 || i >= len(lines) {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(lines[i]))
	return n
}
