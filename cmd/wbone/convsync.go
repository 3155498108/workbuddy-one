// convsync.go 让同一台机器上的多个账号共用一份本地对话历史。
//
// 客户端把所有会话记在 ~/.workbuddy/workbuddy.db 的 sessions 表里，
// 每条记录带 user_id，侧栏按 `user_id = 当前登录账号` 过滤。所以换号之后
// 历史看着像"清空了"，其实文件都还在，只是归属对不上。
//
// 客户端自己从不 UPDATE sessions.user_id（只在新会话 INSERT 时写一次），
// 因此把历史统一归到当前账号是稳定有效的：切换账号时改一次 user_id，
// 所有历史就都回到侧栏里。
//
// 只处理 transport='local'。transport='cloud' 的会话属于云端账号数据，
// 改本地反而会和云端拉取冲突。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ── 系统自带 SQLite ────────────────────────────────────────────────
//
// 为了改一个字段去引一个 10MB 的纯 Go SQLite 驱动不划算。macOS 自带
// /usr/bin/sqlite3（BSD 工具的一部分），能力与官方 CLI 完全一致，够用且不增加体积；
// 走子进程还免掉了 cgo，交叉编译通用二进制时零依赖（见 sqlite_darwin.go）。

// ── 会话归属 ────────────────────────────────────────────────────────

var uidPattern = regexp.MustCompile(`^[0-9a-zA-Z_-]{8,64}$`)

func workbuddyDBPath() string {
	return filepath.Join(userHomeDir(), ".workbuddy", "workbuddy.db")
}

// convStat 是某个账号名下有多少条本地会话。
type convStat struct {
	UID   string `json:"uid"`
	Count int    `json:"count"`
}

// convSummary 是"本地一共有多少条对话、分别挂在谁名下"，以及空间分组的情况。
//
// 5.12 起侧栏按空间分组，空间表也带 user_id：会出现「会话条数全在当前账号下，
// 但空间还挂在别的账号」的假安全状态（侧栏依然看不到历史），所以分开统计。
type convSummary struct {
	Total      int        `json:"total"`
	ByUID      []convStat `json:"by_uid"`
	SpaceTotal int        `json:"space_total"`
	Spaces     []convStat `json:"spaces_by_uid"`
	DBPath     string     `json:"db_path"`
	Missing    bool       `json:"missing"`
}

// scanConversations 只读统计，不改任何东西。
func scanConversations() convSummary {
	out := convSummary{ByUID: []convStat{}, Spaces: []convStat{}, DBPath: workbuddyDBPath()}
	if _, err := os.Stat(out.DBPath); err != nil {
		out.Missing = true
		return out
	}
	d, err := openSQLite(out.DBPath)
	if err != nil {
		out.Missing = true
		return out
	}
	defer d.close()

	rows, err := queryRows(d, `SELECT COALESCE(user_id, ''), COUNT(*) FROM sessions
		WHERE transport = 'local' AND deleted_at IS NULL GROUP BY 1 ORDER BY 2 DESC`)
	if err != nil {
		out.Missing = true
		return out
	}
	for _, r := range rows {
		if len(r) < 2 {
			continue
		}
		n := 0
		fmt.Sscanf(r[1], "%d", &n)
		out.ByUID = append(out.ByUID, convStat{UID: r[0], Count: n})
		out.Total += n
	}

	// 空间分组（5.12+）。口径与客户端一致：本地 + 未删除（deleted_at 为 NULL 或负数）。
	if tableExists(d, "spaces") {
		srows, err := queryRows(d, `SELECT COALESCE(user_id, ''), COUNT(*) FROM spaces
			WHERE transport = 'local' AND (deleted_at IS NULL OR deleted_at < 0)
			GROUP BY 1 ORDER BY 2 DESC`)
		if err == nil {
			for _, r := range srows {
				if len(r) < 2 {
					continue
				}
				n := 0
				fmt.Sscanf(r[1], "%d", &n)
				out.Spaces = append(out.Spaces, convStat{UID: r[0], Count: n})
				out.SpaceTotal += n
			}
		}
	}
	return out
}

// claimResult 一次归户改动的条数：sessions 与 spaces 分开统计。
type claimResult struct {
	Sessions int    `json:"sessions"`
	Spaces   int    `json:"spaces"`
	SpaceErr string `json:"space_error,omitempty"` // 空间归户失败原因（会话已归户）
}

// claimConversations 把全部本地会话归到 uid 名下，返回改动条数。
//
// 会先把数据库整份备份一次（只在确实要改动时才备份），出问题可以还原。
func claimConversations(uid string) (claimResult, error) {
	path := workbuddyDBPath()
	if _, err := os.Stat(path); err != nil {
		return claimResult{}, fmt.Errorf("没找到对话数据库，先打开一次 WorkBuddy 再来")
	}
	// 先备份：这是唯一会被改写的文件，留一份退路。
	if err := backupDBOnce(path); err != nil {
		return claimResult{}, err
	}
	return claimConversationsAt(path, uid)
}

// claimConversationsAt 在指定库上做归户（测试用临时库直接调这里，不走备份）。
//
// 为什么要同时改两张表：WorkBuddy 5.12 起侧栏改成「空间（spaces）优先」——
// spaces 表自己也带 user_id，空间列表按 `user_id = 当前账号` 过滤，空间里的
// 会话再按 (user_id, space_id) 索引取。只改 sessions.user_id 会让会话留在
// 旧账号的空间里，侧栏一个都看不到（这正是「同步对话失效」的原因）。
func claimConversationsAt(path, uid string) (claimResult, error) {
	var res claimResult
	if !uidPattern.MatchString(uid) {
		return res, fmt.Errorf("账号标识不合法：%s", uid)
	}
	d, err := openSQLite(path)
	if err != nil {
		return res, err
	}
	defer d.close()

	u := escapeSQL(uid)
	sessSQL := fmt.Sprintf(`UPDATE sessions SET user_id = '%s'
		WHERE transport = 'local' AND (user_id IS NULL OR user_id <> '%s');
		SELECT changes();`, u, u)
	spaceSQL := fmt.Sprintf(`UPDATE spaces SET user_id = '%s'
		WHERE transport = 'local' AND (user_id IS NULL OR user_id <> '%s');
		SELECT changes();`, u, u)

	// 一个脚本、一条连接、一个 IMMEDIATE 事务：两条 UPDATE 要么一起生效、
	// 要么一起回滚。sqlite3 CLI 遇错即停（-bail）。
	hasSpaces := tableExists(d, "spaces")
	script := func(withSpaces bool) ([]string, error) {
		var b strings.Builder
		b.WriteString("BEGIN IMMEDIATE;\n")
		b.WriteString(sessSQL)
		b.WriteString("\n")
		if withSpaces {
			b.WriteString(spaceSQL)
			b.WriteString("\n")
		}
		b.WriteString("COMMIT;\n")
		return d.script(b.String())
	}
	lines, err := script(hasSpaces)
	if err != nil && hasSpaces {
		// 空间归户：老版本客户端没有这张表，有才改；万一改不动（列名变化等），
		// 只降级成「和旧版一样只归会话」，并在结果里带出原因，不做整体回滚——
		// 否则用户连原有的会话归户都拿不到。
		if r2, e2 := script(false); e2 != nil {
			return res, err // 会话那句本身也失败了，报原始错误
		} else {
			res.Sessions = atoiLine(r2, 0)
			res.SpaceErr = err.Error()
			logf("对话同步：空间归户失败（会话已归户）：%v", err)
			return res, nil
		}
	}
	if err != nil {
		return res, err
	}
	res.Sessions = atoiLine(lines, 0)
	if hasSpaces {
		res.Spaces = atoiLine(lines, 1)
	}
	return res, nil
}

// tableExists 判断表是否存在（sqlite_master 只读查询，量极小）。
func tableExists(d *sqliteDB, name string) bool {
	rows, err := queryRows(d, "SELECT name FROM sqlite_master WHERE type='table' AND name='"+escapeSQL(name)+"'")
	return err == nil && len(rows) > 0
}

func escapeSQL(s string) string {
	out := make([]rune, 0, len(s)+8)
	for _, r := range s {
		if r == '\'' {
			out = append(out, '\'')
		}
		out = append(out, r)
	}
	return string(out)
}

// backupDBOnce 每天最多留一份数据库备份，避免目录膨胀。
func backupDBOnce(path string) error {
	dir := filepath.Join(baseDir(), "backup")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, "workbuddy-db-"+time.Now().Format("20060102")+".db")
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	src, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("备份数据库失败：%w", err)
	}
	defer src.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("备份数据库失败：%w", err)
	}
	if _, err := out.ReadFrom(src); err != nil {
		out.Close()
		os.Remove(tmp)
		return fmt.Errorf("备份数据库失败：%w", err)
	}
	out.Close()
	return os.Rename(tmp, dst)
}

// ── 用户偏好 ────────────────────────────────────────────────────────

type prefs struct {
	ShareConversations bool `json:"share_conversations"`

	// 更新相关（update.go）。
	//
	// V1.0.7 起更新是全自动的（查到就装、装完自己重启），原来那两个开关
	// update_check_off / update_auto_apply 已经删掉——留着只会让人以为
	// 自己能关掉，实际关不掉。老 prefs.json 里残留这两个键会被忽略。
	LastUpdateCheck int64  `json:"last_update_check,omitempty"` // unix 秒
	UpdateFeed      string `json:"update_feed,omitempty"`       // 自定义更新源（GitHub API 形状）
	UpdateToken     string `json:"update_token,omitempty"`      // GitHub token，仅用于提高 API 额度
	UpdateMirror    string `json:"update_mirror,omitempty"`     // 上次下载成功的加速前缀，下次优先用它
}

func prefsPath() string { return filepath.Join(baseDir(), "data", "prefs.json") }

func readPrefs() prefs {
	var p prefs
	if b, err := os.ReadFile(prefsPath()); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}

func writePrefs(p prefs) {
	_ = os.MkdirAll(filepath.Dir(prefsPath()), 0o755)
	if b, err := json.MarshalIndent(p, "", "  "); err == nil {
		_ = os.WriteFile(prefsPath(), b, 0o644)
	}
}

// syncAfterSwitch 切号后（客户端已关闭）把历史归到新账号。
func syncAfterSwitch(uid string) {
	if !readPrefs().ShareConversations {
		return
	}
	res, err := claimConversations(uid)
	if err != nil {
		logf("对话同步失败：%v", err)
		return
	}
	logf("对话同步：%d 条本地会话、%d 个空间已归到 %s", res.Sessions, res.Spaces, shortUID(uid))
}
