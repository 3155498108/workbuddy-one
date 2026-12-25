package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestBaseDirsWorksAsCwd 钉住「从 Finder 启动时工作目录是 /」这个坑：
// 网关默认配置里的 ./auths、./data/... 都是相对路径，必须能落在数据目录下。
func TestBaseDirsWorksAsCwd(t *testing.T) {
	dir := t.TempDir()
	old := exeDir
	exeDir = dir
	defer func() { exeDir = old }()

	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(oldWd) }()
	// 模拟 Finder 启动：先切到只读的 /，再验证切换到 baseDir 后能建 ./auths。
	if err := os.Chdir("/"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(baseDir()); err != nil {
		t.Fatalf("切换工作目录到数据目录失败：%v", err)
	}
	if err := os.MkdirAll("./auths", 0o755); err != nil {
		t.Fatalf("应该能在数据目录下创建 ./auths：%v", err)
	}
	want, _ := filepath.EvalSymlinks(filepath.Join(dir, "auths"))
	got, _ := filepath.EvalSymlinks(filepath.Join(baseDir(), "auths"))
	if got != want {
		t.Fatalf("auths 落在了 %s，期望 %s", got, want)
	}
}
