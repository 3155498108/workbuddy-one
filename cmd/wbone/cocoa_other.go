//go:build !darwin

package main

// runCocoaApp 只用于 macOS 桌面版；非 darwin 编译（CI 的 Linux 单测）时占位阻塞。
func runCocoaApp() { select {} }
