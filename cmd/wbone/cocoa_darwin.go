//go:build darwin

// cocoa_darwin.go 让 .app 以标准 macOS GUI 应用身份运行：
//   - Dock 图标、菜单栏、Cmd+Tab、Launchpad 可见（Info.plist 不再隐藏为后台进程）；
//   - 再次点击图标 / 在 Launchpad 或 Spotlight 里重新打开已运行的实例时，
//     收到 applicationShouldHandleReopen，把 Chrome 的 --app 窗口叫到前台；
//   - 菜单「退出」或 Cmd+Q 走正常收尾（关窗口、清临时 profile）。
package main

/*
#cgo LDFLAGS: -framework Cocoa
void wbCocoaRun(void);
*/
import "C"

// runCocoaApp 在进程主线程跑 AppKit 事件循环（调用前必须 runtime.LockOSThread）。
func runCocoaApp() { C.wbCocoaRun() }

//export wboneOnReopen
func wboneOnReopen() {
	go func() {
		logf("收到重新打开请求，唤出窗口")
		if browserAlive() {
			ensureVisibleSelf(4)
		}
	}()
}

//export wboneOnQuit
func wboneOnQuit() {
	go shutdown()
}
