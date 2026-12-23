package upstream

import "testing"

// 客户端 5.13.1 起 buddyapp_enter_click 的 isFirstPage 是布尔；旧的字符串 "1" 会被
// 服务端格式校验整条丢弃（code 10001 dropped=1），进而让整批上报报错。
func TestBuddyAppSequenceEnterClickUsesBoolFirstPage(t *testing.T) {
	evs := DesktopBuddyAppSequence("cb_x", "测试应用")
	if len(evs) != 5 {
		t.Fatalf("events=%d, want 5", len(evs))
	}
	var enter DesktopEvent
	for _, e := range evs {
		if e["eventCode"] == "buddyapp_enter_click" {
			enter = e
		}
	}
	if enter == nil {
		t.Fatal("缺少 buddyapp_enter_click")
	}
	v, ok := enter["isFirstPage"].(bool)
	if !ok {
		t.Fatalf("isFirstPage 应为 bool，实际 %T(%v)", enter["isFirstPage"], enter["isFirstPage"])
	}
	if !v {
		t.Error("isFirstPage 应为 true")
	}
	if enter["elementId"] != "cb_x" || enter["elementName"] != "测试应用" {
		t.Errorf("身份字段错: %v / %v", enter["elementId"], enter["elementName"])
	}
	// 其余四条不该带 isFirstPage。
	for _, e := range evs {
		if e["eventCode"] != "buddyapp_enter_click" {
			if _, has := e["isFirstPage"]; has {
				t.Errorf("%v 不该带 isFirstPage", e["eventCode"])
			}
		}
	}
}
