package main

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"testing"

	"trail_map/internal/config"
	"trail_map/internal/tiles"
)

func TestListMapsEmpty(t *testing.T) {
	srv, err := tiles.New(t.TempDir(), nil) // 空目录：无本地地图、无 DEM
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a := NewApp("", srv, "")
	out, err := a.ListMaps()
	if err != nil {
		t.Fatal(err)
	}
	// 默认配置下在线源启用：无本地地图但应只有在线源
	var items []struct {
		ID    string `json:"id"`
		Group string `json:"group"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Group != "online" {
			t.Errorf("空目录不应有本地地图: %v", it.ID)
		}
	}
	if len(items) != 4 {
		t.Errorf("默认配置应有 4 个在线源, 得到 %d", len(items))
	}

	// 全部在线源禁用 → 空列表
	cfg := config.Default()
	cfg.Online.OSM.Enabled = false
	cfg.Online.OpenTopoMap.Enabled = false
	cfg.Online.EsriImagery.Enabled = false
	cfg.Online.OpenFreeMap.Enabled = false
	a2 := NewApp("", srv, "", cfg)
	out2, err := a2.ListMaps()
	if err != nil {
		t.Fatal(err)
	}
	if out2 != "[]" {
		t.Errorf("全部禁用且无本地地图时应返回 [], 得到 %s", out2)
	}
}

func TestListMapsRealData(t *testing.T) {
	dir := tiles.MapsDir()
	srv, err := tiles.New(dir, nil)
	if err != nil {
		t.Skipf("数据目录不可用: %v", err)
	}
	defer srv.Close()
	a := NewApp(dir, srv, "")
	out, err := a.ListMaps()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ListMaps: %s", out)
	if len(srv.Maps()) > 0 && out == "[]" {
		t.Error("已发现地图但 ListMaps 返回空")
	}
}

func TestVersionSet(t *testing.T) {
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(Version) {
		t.Errorf("Version = %q, 应为 x.y.z 格式", Version)
	}
}

// TestLoadFileSample 验证多选加载共用的 loadFile 解析示例 KML。
func TestLoadFileSample(t *testing.T) {
	a := NewApp("", nil, "")
	out, err := a.loadFile(filepath.Join("..", "救援队点位.kml"))
	if err != nil {
		t.Skipf("示例 KML 不可用: %v", err)
	}
	var obj struct {
		Name    string `json:"name"`
		GeoJSON struct {
			Type     string `json:"type"`
			Features []any  `json:"features"`
		} `json:"geojson"`
	}
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		t.Fatalf("loadFile 输出非法 JSON: %v", err)
	}
	if obj.Name != "救援队点位.kml" {
		t.Errorf("name = %q", obj.Name)
	}
	if obj.GeoJSON.Type != "FeatureCollection" || len(obj.GeoJSON.Features) != 26 {
		t.Errorf("期望 26 个要素, 得到 %d", len(obj.GeoJSON.Features))
	}
}

// 启动目录扫描已于 v1.12.0 移除（LoadTracksFromDir/LoadStartupTracks 删除），
// 轨迹加载只走打开对话框/拖放/收藏/会话恢复。

const sampleKML = `<?xml version="1.0"?><kml xmlns="http://www.opengis.net/kml/2.2"><Document><Placemark><name>P1</name><Point><coordinates>113.0,23.0,10</coordinates></Point></Placemark></Document></kml>`

const sampleGPX = `<?xml version="1.0"?><gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1"><wpt lat="23.1" lon="113.1"><name>W1</name></wpt></gpx>`

// 回归（v0.20.1）：设置里选择本地 mbtiles 目录保存后必须落盘，下次启动
// （重新 Load 同一配置目录）仍能读回；非法目录应被拒绝。
func TestSaveConfigDataDirPersists(t *testing.T) {
	cfgDir := t.TempDir()
	mapsDir := t.TempDir()
	cfg, err := config.Load(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := tiles.New(mapsDir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a := NewApp(mapsDir, srv, "", cfg)

	next := cfg.Clone()
	next.DataDir = mapsDir
	next.UI.OverlapPx = 7.5
	js, err := json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveConfig(string(js)); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	// 模拟下次启动：重新从同一配置目录加载
	reloaded, err := config.Load(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.DataDir != mapsDir {
		t.Fatalf("重启后 mbtiles 目录丢失: 期望 %s, 得到 %q", mapsDir, reloaded.DataDir)
	}
	if reloaded.UI.OverlapPx != 7.5 {
		t.Errorf("同一配置里的其它字段也应持久化, 得到 %v", reloaded.UI.OverlapPx)
	}
	if srv.MapsDir != mapsDir {
		t.Errorf("保存后瓦片服务应热切换到 %s, 得到 %s", mapsDir, srv.MapsDir)
	}

	// 不存在的目录应拒绝保存，且不破坏已有配置
	bad := cfg.Clone()
	bad.DataDir = filepath.Join(mapsDir, "not-exists")
	js, _ = json.Marshal(bad)
	if _, err := a.SaveConfig(string(js)); err == nil {
		t.Error("不存在的目录应报错")
	}
	reloaded, err = config.Load(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.DataDir != mapsDir {
		t.Errorf("保存失败不应破坏配置: %q", reloaded.DataDir)
	}
}
