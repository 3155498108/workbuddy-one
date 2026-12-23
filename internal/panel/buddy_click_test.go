package panel

import (
	"strings"
	"testing"
)

// 新任务 Buddy_APP_Click（体验「发现应用」）必须挂上动作码表，否则任务中心扫不到、
// 一键完成报「无法自动完成」。
func TestBuddyAppClickActionRegistered(t *testing.T) {
	act := autoActionFor("Buddy_APP_Click")
	if act == nil {
		t.Fatal("Buddy_APP_Click 未注册到 autoActions")
	}
	if act.run == nil {
		t.Fatal("Buddy_APP_Click 的 run 为空")
	}
	if !strings.Contains(act.Desc, "发现应用") {
		t.Errorf("Desc 未说明「发现应用」: %q", act.Desc)
	}
	// 共用 runBuddyApp：老的 Buddy_App / Buddy_App_QQ 不能被挤掉。
	for _, code := range []string{"Buddy_App", "Buddy_App_QQ", "Buddy_APP_Click"} {
		a := autoActionFor(code)
		if a == nil || a.run == nil {
			t.Errorf("%s 动作丢失", code)
		}
	}
}
