package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 建一个最小可用的会话库：只要 sessions / spaces 两张表里被同步用到的列。
func makeConvDB(t *testing.T, withSpaces bool) (*sqliteDB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workbuddy.db")
	d, err := openSQLite(path)
	if err != nil {
		t.Skipf("本机没有 winsqlite3，跳过：%v", err)
	}
	if err := d.exec(`CREATE TABLE sessions(
		id TEXT, user_id TEXT, transport TEXT, deleted_at INTEGER)`); err != nil {
		t.Fatalf("建 sessions: %v", err)
	}
	if withSpaces {
		if err := d.exec(`CREATE TABLE spaces(
			id TEXT, user_id TEXT, transport TEXT, status TEXT, deleted_at INTEGER)`); err != nil {
			t.Fatalf("建 spaces: %v", err)
		}
	}
	return d, path
}

// 5.12 起侧栏按空间过滤，空间必须跟着会话一起归户——只改 sessions 会让历史「消失」。
func TestClaimConversationsClaimsSpaces(t *testing.T) {
	const (
		oldUID = "11111111-1111-1111-1111-111111111111"
		newUID = "22222222-2222-2222-2222-222222222222" // 目标账号
	)
	d, path := makeConvDB(t, true)
	defer d.close()

	mustExec := func(q string) {
		t.Helper()
		if err := d.exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// 本地会话三条在旧账号下、一条云会话（不该被改）。
	mustExec(`INSERT INTO sessions VALUES ('s1','` + oldUID + `','local',NULL)`)
	mustExec(`INSERT INTO sessions VALUES ('s2','` + oldUID + `','local',NULL)`)
	mustExec(`INSERT INTO sessions VALUES ('s3',NULL,'local',NULL)`)
	mustExec(`INSERT INTO sessions VALUES ('c1','` + oldUID + `','cloud',NULL)`)
	// 空间：两个旧账号、一个已经是目标账号（不该被算进改动）。
	mustExec(`INSERT INTO spaces VALUES ('sp1','` + oldUID + `','local','active',-1)`)
	mustExec(`INSERT INTO spaces VALUES ('sp2','` + oldUID + `','local','active',-1)`)
	mustExec(`INSERT INTO spaces VALUES ('sp3','` + newUID + `','local','active',-1)`)
	// 云空间也不该动。
	mustExec(`INSERT INTO spaces VALUES ('sp4','` + oldUID + `','cloud','active',NULL)`)

	res, err := claimConversationsAt(path, newUID)
	if err != nil {
		t.Fatalf("归户失败: %v", err)
	}
	if res.Sessions != 3 {
		t.Errorf("sessions 改动 = %d, 期望 3（云会话不计）", res.Sessions)
	}
	if res.Spaces != 2 {
		t.Errorf("spaces 改动 = %d, 期望 2（已是目标账号/云空间不计）", res.Spaces)
	}

	rows, err := queryRows(d, `SELECT id || ':' || COALESCE(user_id,'<null>') FROM sessions ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r[0][:2]] = r[0]
	}
	for _, id := range []string{"s1", "s2", "s3"} {
		if got[id] != id+":"+newUID {
			t.Errorf("会话 %s 未归户: %s", id, got[id])
		}
	}
	if got["c1"] != "c1:"+oldUID {
		t.Errorf("云会话被改了: %s", got["c1"])
	}

	srows, _ := queryRows(d, `SELECT id || ':' || COALESCE(user_id,'<null>') FROM spaces ORDER BY id`)
	smap := map[string]string{}
	for _, r := range srows {
		smap[r[0][:3]] = r[0]
	}
	for _, id := range []string{"sp1", "sp2"} {
		if smap[id] != id+":"+newUID {
			t.Errorf("空间 %s 未归户: %s", id, smap[id])
		}
	}
	if smap["sp4"] != "sp4:"+oldUID {
		t.Errorf("云空间被改了: %s", smap["sp4"])
	}
}

// 老版本客户端没有 spaces 表：不能因此把整个同步判失败。
func TestClaimConversationsWithoutSpacesTable(t *testing.T) {
	d, path := makeConvDB(t, false)
	defer d.close()
	if err := d.exec(`INSERT INTO sessions VALUES ('s1','old-uid-0001','local',NULL)`); err != nil {
		t.Fatal(err)
	}
	res, err := claimConversationsAt(path, "33333333-3333-3333-3333-333333333333")
	if err != nil {
		t.Fatalf("缺 spaces 表不该报错: %v", err)
	}
	if res.Sessions != 1 || res.Spaces != 0 {
		t.Errorf("res=%+v, 期望 sessions=1 spaces=0", res)
	}
}

// 账号标识非法时必须在动库之前就拒绝（防止把 SQL 拼坏）。
func TestClaimConversationsRejectsBadUID(t *testing.T) {
	d, path := makeConvDB(t, true)
	defer d.close()
	if _, err := claimConversationsAt(path, "uid'; DROP TABLE sessions;--"); err == nil {
		t.Fatal("非法 uid 应该被拒绝")
	}
	// 表还在。
	if !tableExists(d, "sessions") {
		t.Fatal("sessions 表被 DROP 了")
	}
}

func TestTableExists(t *testing.T) {
	d, _ := makeConvDB(t, true)
	defer d.close()
	if !tableExists(d, "spaces") {
		t.Error("spaces 应存在")
	}
	if tableExists(d, "nope_table") {
		t.Error("nope_table 不该存在")
	}
}

// 界面必须能看到「空间还挂在别的账号」这个状态——否则它会显示「全部对话都在当前账号名下」，
// 而侧栏其实一片空白（5.12 的真实故障现象）。
func TestUIWarnsStaleSpaces(t *testing.T) {
	raw, err := os.ReadFile("ui.html")
	if err != nil {
		t.Fatalf("读 ui.html: %v", err)
	}
	page := string(raw)
	for _, want := range []string{"spaces_by_uid", "spaceOthers", "空间分组挂在其他账号"} {
		if !strings.Contains(page, want) {
			t.Errorf("ui.html 缺少 %q：空间未归户时界面会误报「全部在当前账号名下」", want)
		}
	}
}
