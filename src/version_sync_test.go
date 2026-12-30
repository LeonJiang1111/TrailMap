package main

import (
	"os"
	"regexp"
	"testing"
)

// 防漂移：Wails v3 的版本号分布在 build/config.yml（info.version）、
// build/darwin/Info.plist 与 Windows info.json/manifest，
// 都必须与 version.go 的 Version 一致（应用标题、导出 creator 也用它）。
func TestVersionSync(t *testing.T) {
	cfg, err := os.ReadFile("build/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*version:\s*"([^"]+)"`).FindStringSubmatch(string(cfg))
	if m == nil {
		t.Fatal("build/config.yml 缺少 info.version")
	}
	if m[1] != Version {
		t.Errorf("build/config.yml version=%q 与 version.go Version=%q 不一致", m[1], Version)
	}

	plist, err := os.ReadFile("build/darwin/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"CFBundleShortVersionString", "CFBundleVersion"} {
		re := regexp.MustCompile(`(?s)<key>` + key + `</key>\s*<string>([^<]+)</string>`)
		mm := re.FindStringSubmatch(string(plist))
		if mm == nil {
			t.Fatalf("Info.plist 缺少 %s", key)
		}
		if mm[1] != Version {
			t.Errorf("Info.plist %s=%q 与 version.go Version=%q 不一致", key, mm[1], Version)
		}
	}
	// README 顶部「当前版本」也必须同步（历史上一直漏改，容易与实际版本脱节）
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	rm := regexp.MustCompile(`\*\*当前版本：([0-9]+\.[0-9]+\.[0-9]+)\*\*`).FindStringSubmatch(string(readme))
	if rm == nil {
		t.Fatal("README.md 缺少「当前版本：x.y.z」标注")
	}
	if rm[1] != Version {
		t.Errorf("README 当前版本=%q 与 version.go Version=%q 不一致", rm[1], Version)
	}

	// Windows 文件属性与清单同样必须同步，避免 About/属性仍显示旧版本。
	winInfo, err := os.ReadFile("build/windows/info.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"file_version", "product_version", "FileVersion", "ProductVersion"} {
		re := regexp.MustCompile(`"` + key + `":\s*"([^"]+)"`)
		mm := re.FindStringSubmatch(string(winInfo))
		if mm == nil {
			t.Fatalf("Windows info.json 缺少 %s", key)
		}
		if mm[1] != Version {
			t.Errorf("Windows info.json %s=%q 与 Version=%q 不一致", key, mm[1], Version)
		}
	}
	manifest, err := os.ReadFile("build/windows/wails.exe.manifest")
	if err != nil {
		t.Fatal(err)
	}
	mm := regexp.MustCompile(`name="com\.leon\.trailmap" version="([^"]+)"`).FindStringSubmatch(string(manifest))
	if mm == nil || mm[1] != Version {
		t.Errorf("Windows manifest 版本与 Version=%q 不一致", Version)
	}

	// 可执行文件名必须与打包任务（Taskfile APP_NAME）一致
	if !regexp.MustCompile(`(?s)<key>CFBundleExecutable</key>\s*<string>trail_map</string>`).MatchString(string(plist)) {
		t.Error("Info.plist CFBundleExecutable 应为 trail_map")
	}
}
