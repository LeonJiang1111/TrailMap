package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"trail_map/internal/config"
	"trail_map/internal/session"
)

var sessionKeyRe = regexp.MustCompile(`(?m)^(\[window\]|last_map[[:space:]]*=)`)

func hasSessionKeys(tomlText string) bool { return sessionKeyRe.MatchString(tomlText) }

// 会话态（视图/窗口尺寸/上次底图）写 session.json，不触发配置文件重写。
func TestSessionStateSeparatedFromConfig(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, config.FileName)
	before, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	sess := session.OpenAt(filepath.Join(dir, "session.json"))
	a := NewApp("", nil, "", cfg)
	a.setSession(sess)

	if err := a.SaveView(113.4021, 23.2934, 14.5); err != nil {
		t.Fatalf("SaveView 失败: %v", err)
	}
	if err := a.SetLastMap("example-topo"); err != nil {
		t.Fatalf("SetLastMap 失败: %v", err)
	}
	a.SaveWindowState(1440, 960)

	// 配置文件内容应完全未变（没有 last_map / [window]，也没被重写）
	after, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("会话操作不应改写配置文件")
	}
	if hasSessionKeys(string(after)) {
		t.Errorf("配置文件仍含会话字段:\n%s", after)
	}

	// 会话文件已落盘，重开可读回
	reopened := session.OpenAt(filepath.Join(dir, "session.json")).Snapshot()
	if reopened.LastMap != "example-topo" || reopened.View.Zoom != 14.5 || reopened.View.Width != 1440 {
		t.Fatalf("会话态未持久化: %+v", reopened)
	}

	// GetConfig 仍按前端既有形状返回 lastMap 与 defaults.view
	raw, err := a.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		LastMap  string `json:"lastMap"`
		Session  string `json:"sessionPath"`
		Defaults struct {
			View struct {
				Lng, Lat, Zoom float64
			}
		}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.LastMap != "example-topo" || out.Defaults.View.Zoom != 14.5 {
		t.Errorf("GetConfig 未合并会话态: %+v", out)
	}
	if out.Session == "" {
		t.Errorf("GetConfig 应返回 sessionPath")
	}
}

// 收藏目录树展开状态：写会话态、重启可读回，且不污染配置文件。
func TestFavExpandedPersistedInSession(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	sessPath := filepath.Join(dir, "session.json")
	a := NewApp("", nil, "", cfg)
	a.setSession(session.OpenAt(sessPath))

	if err := a.SaveFavExpanded(`["2026年赛事","2026年赛事/20261025 云开山","2026年赛事"]`); err != nil {
		t.Fatalf("SaveFavExpanded 失败: %v", err)
	}
	got := session.OpenAt(sessPath).Snapshot().FavExpanded
	if len(got) != 2 || got[0] != "2026年赛事" || got[1] != "2026年赛事/20261025 云开山" {
		t.Fatalf("展开状态未按预期去重落盘: %v", got)
	}

	// 只记展开目录：清空后重新写入只剩一个
	if err := a.SaveFavExpanded(`["2026年赛事"]`); err != nil {
		t.Fatal(err)
	}
	if got := session.OpenAt(sessPath).Snapshot().FavExpanded; len(got) != 1 || got[0] != "2026年赛事" {
		t.Fatalf("折叠后的状态未覆盖旧值: %v", got)
	}

	// GetConfig 下发给前端，供启动还原
	raw, err := a.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Defaults struct {
			FavExpanded []string `json:"favExpanded"`
		} `json:"defaults"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Defaults.FavExpanded) != 1 || out.Defaults.FavExpanded[0] != "2026年赛事" {
		t.Fatalf("GetConfig 未下发 favExpanded: %+v", out.Defaults)
	}

	// 非法输入要报错而不是写坏会话
	if err := a.SaveFavExpanded(`not-json`); err == nil {
		t.Error("非法 JSON 应返回错误")
	}
}
