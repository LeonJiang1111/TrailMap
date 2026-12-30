package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 防回归：wails3 generate bindings 必须带 -b（bundled runtime）。
// 不带 -b 时生成的绑定 import "@wailsio/runtime"（npm 裸模块说明符），
// 浏览器无打包器无法解析 → 整个模块图加载失败、window.go 不注入，
// 表现为所有按钮无响应、会话缓存不加载（v0.35.0 事故）。
func TestBindingsBundledRuntimeImport(t *testing.T) {
	err := filepath.WalkDir("frontend/bindings", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), `"@wailsio/runtime"`) || strings.Contains(string(data), `'@wailsio/runtime'`) {
			t.Errorf("%s 引用了 @wailsio/runtime（应用 wails3 generate bindings -b 重新生成）", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
