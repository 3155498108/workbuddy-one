// api.go 账号页的本地接口（挂在 /accounts/api/ 下，与网关同源同端口）。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type accountResp struct {
	UID      string   `json:"uid"`
	Nickname string   `json:"nickname"`
	UIN      string   `json:"uin,omitempty"`
	SavedAt  string   `json:"saved_at,omitempty"`
	Lines    []string `json:"lines"`
	Active   bool     `json:"active"`

	// ExpiresAt 该账号 refresh token 的硬到期时间（Unix 秒，0 = 不知道）。
	// 客户端的 refresh token 是 30 天滚动：每成功续期一次就重置为「当时 + 30 天」。
	// 超过这个时间必须重新登录——但注意**没到期也可能要重登**，见下。
	ExpiresAt int64 `json:"expires_at,omitempty"`
	// LastRefreshAt 该账号最后一次成功续期的时间（Unix 秒）。这才是真正的倒计时起点：
	// 客户端每次刷新都会换一份新 refresh token 并把旧的作废，而它只写活动文件，
	// 所以「多久没在客户端里跑过」比「到期时间」更能预示会不会掉登录。
	LastRefreshAt int64 `json:"last_refresh_at,omitempty"`
}

type stateResp struct {
	OK       bool          `json:"ok"`
	Current  []accountResp `json:"current"`
	Running  bool          `json:"running"`
	Accounts []accountResp `json:"accounts"`
	AuthDir  string        `json:"auth_dir"`
	Client   string        `json:"client"`
	Port     string        `json:"port"`
	Version  string        `json:"version"`

	// ListenNote 换过端口时的说明（默认端口被占用导致）。空 = 正常。
	// 这个必须让用户看见：API 地址变了，外部调用方要跟着改，不能默默换掉。
	ListenNote string `json:"listen_note,omitempty"`

	// 对话同步：所有账号共用一份本地对话历史。
	ShareConvs bool        `json:"share_convs"`
	Convs      convSummary `json:"convs"`
}

func buildState() stateResp {
	list := accounts()
	cur := []accountResp{}
	for _, a := range list {
		if a.Active {
			cur = append(cur, a)
		}
	}
	client := findClient()
	if client == "" {
		client = "未找到"
	}
	return stateResp{
		OK:       true,
		Current:  cur,
		Running:  clientRunning(),
		Accounts: list,
		AuthDir:  authDir(),
		Client:   client,
		Port:     appPort,
		Version:  appVersion,

		ListenNote: listenNote,

		ShareConvs: readPrefs().ShareConversations,
		Convs:      scanConversations(),
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, msg string) {
	writeJSON(w, map[string]any{"ok": false, "error": msg})
}

func doSwitch(uid string, restart bool) (string, error) {
	if uid == "" {
		return "", fmt.Errorf("缺少账号标识")
	}
	if len(snapshotsOf(uid)) == 0 {
		return "", fmt.Errorf("这个账号没有保存过快照")
	}
	// 用权威口径判断「是否已经在目标账号上」。以前这里遍历所有活动线路，只要
	// 有一条指向目标账号就当成无需切换——而切号历史残留正好会让旧账号仍留在
	// 某条线路上，于是用户点「切换到账号1」永远得到「当前已经在这个账号上」，
	// 卡死在账号2（issue #1 的「可以切换，无法切回」）。
	if sameAccount(uid) {
		return "当前已经在这个账号上，无需切换", nil
	}
	wasRunning := clientRunning()
	if wasRunning {
		killClient() // 先退出客户端，避免凭据文件被占用或在退出时被回写覆盖
	}
	if err := switchTo(uid); err != nil {
		if wasRunning {
			_ = restartClient()
		}
		return "", err
	}
	// 客户端此时已退出，正好改数据库：把本地历史全部归到新账号名下，
	// 切过去侧栏就能看到之前所有对话（开关关闭时这里什么都不做）。
	syncAfterSwitch(uid)
	note := credNote(uid)
	if restart || wasRunning {
		if err := restartClient(); err != nil {
			return "已切换，但自动启动客户端失败，请手动打开 WorkBuddy", nil
		}
		// 客户端启动后会自己续期并写回新的 refresh token，那时再同步一次快照，
		// 否则快照里留的是切走时那份旧的，下次切回来又要登录。
		go syncSnapshotsSoon()
		return "已切换，WorkBuddy 正在重新启动" + note, nil
	}
	return "已切换，下次启动 WorkBuddy 即为新账号" + note, nil
}

// registerAccounts 把账号页的接口注册到网关的同一套路由上。
func registerAccounts(mux *http.ServeMux) {
	mux.HandleFunc("GET /accounts/api/state", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		writeJSON(w, buildState())
	})
	mux.HandleFunc("GET /accounts/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		// 只回一个身份标记，不做任何 IO：这个接口被启动自检（ownInstance）
		// 高频调用，绝不能碰数据库——/accounts/api/state 要扫对话库，
		// WorkBuddy 客户端锁着库时会卡到超时，自检就会误判「端口上不是自己」。
		writeJSON(w, map[string]any{"ok": true, "app": "wbone", "version": appVersion})
	})
	mux.HandleFunc("POST /accounts/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /accounts/api/save", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		n, err := saveCurrent()
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "message": fmt.Sprintf("已保存 %d 条线路的登录态", n)})
	})
	mux.HandleFunc("POST /accounts/api/switch", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		var req struct {
			UID     string `json:"uid"`
			Restart bool   `json:"restart"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		msg, err := doSwitch(req.UID, req.Restart)
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "message": msg})
	})
	mux.HandleFunc("POST /accounts/api/rename", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		var req struct {
			UID      string `json:"uid"`
			Nickname string `json:"nickname"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		name := strings.TrimSpace(req.Nickname)
		if req.UID == "" || name == "" {
			writeErr(w, "账号或名称不能为空")
			return
		}
		m := readMeta(req.UID)
		m.UID = req.UID
		m.Nickname = name
		writeMeta(m)
		writeJSON(w, map[string]any{"ok": true, "message": "已改名"})
	})
	mux.HandleFunc("POST /accounts/api/restart", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		if clientRunning() {
			killClient()
		}
		if err := restartClient(); err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "message": "客户端已重启"})
	})
	mux.HandleFunc("POST /accounts/api/convsync", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		var req struct {
			Share bool `json:"share"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		p := readPrefs()
		p.ShareConversations = req.Share
		writePrefs(p)
		msg := "已关闭对话同步"
		if req.Share {
			msg = "已开启：以后每次切换账号，历史对话都会跟着过去"
		}
		writeJSON(w, map[string]any{"ok": true, "message": msg, "share": req.Share})
	})
	mux.HandleFunc("POST /accounts/api/convsync/apply", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		uid, name := primaryIdentity()
		if uid == "" {
			writeErr(w, "读不到当前账号，请先登录 WorkBuddy")
			return
		}
		wasRunning := clientRunning()
		if wasRunning {
			// 客户端握着数据库又在内存里缓存着会话列表，改完必须重启才会重新读。
			killClient()
		}
		res, err := claimConversations(uid)
		if err == nil && (wasRunning || readPrefs().ShareConversations) {
			_ = restartClient()
		}
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		who := name
		if who == "" {
			who = shortUID(uid)
		}
		msg := fmt.Sprintf("已把 %d 条对话归到「%s」名下", res.Sessions, who)
		if res.Spaces > 0 {
			msg = fmt.Sprintf("已把 %d 条对话、%d 个空间归到「%s」名下", res.Sessions, res.Spaces, who)
		}
		if res.SpaceErr != "" {
			msg += "（空间归户失败：" + res.SpaceErr + "，历史可能仍分组在旧账号下）"
		}
		writeJSON(w, map[string]any{
			"ok":      true,
			"changed": res.Sessions,
			"spaces":  res.Spaces,
			"message": msg,
		})
	})
	mux.HandleFunc("POST /accounts/api/focus", func(w http.ResponseWriter, r *http.Request) {
		lastSeen.Store(time.Now().UnixNano())
		// 切号后 WorkBuddy 客户端会重新启动并抢到前台，管家窗口被压在后面。
		// 用户以为管家没了就会再点一次图标——那正是产生孤儿窗口的源头。
		// 浏览器进程已经没了就不用再花两秒等窗口出现——直接让位，快一点。
		h := uintptr(0)
		if browserAlive() {
			h = ensureVisibleSelf(4)
		}
		writeJSON(w, map[string]any{"ok": true, "found": h != 0})
		// 手上已经没有窗口了（用户刚关掉窗口，本进程还在等心跳过期才收摊）。
		// 与其让新进程干等二十秒，不如现在就退出让位，用户点一次就能起来。
		// 复查一遍浏览器进程：窗口标题暂时匹配不上时（Edge 自我重启的瞬间）
		// 不能误判成「窗口没了」，那会平白杀掉一个好好的窗口。
		if h == 0 && !browserAlive() {
			go func() {
				time.Sleep(300 * time.Millisecond)
				logf("被唤出时确认窗口已不在，退出让位")
				shutdown()
			}()
		}
	})
	mux.HandleFunc("POST /accounts/api/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true})
		go func() {
			time.Sleep(200 * time.Millisecond)
			shutdown()
		}()
	})
}
