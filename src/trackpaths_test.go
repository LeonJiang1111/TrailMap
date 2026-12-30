package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testKML = `<?xml version="1.0" encoding="UTF-8"?>
<kml xmlns="http://www.opengis.net/kml/2.2"><Placemark><name>A</name><Point><coordinates>113.0,24.0,100</coordinates></Point></Placemark></kml>`

func writeTemp(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

// 路径加载：有效 KML（含大写扩展名）、扩展名过滤、目录拒绝、解析失败保留 name+error
func TestLoadTrackPathsMixed(t *testing.T) {
	a := &App{}
	dir := t.TempDir()
	goodKML := writeTemp(t, dir, "good.kml", testKML)
	upperGPX := writeTemp(t, dir, "upper.GPX", `<?xml version="1.0"?>
<gpx version="1.1" creator="test" xmlns="http://www.topografix.com/GPX/1/1"><wpt lat="24.0" lon="113.0"><name>B</name></wpt></gpx>`)
	txtFile := writeTemp(t, dir, "notes.txt", "hello")
	badKML := writeTemp(t, dir, "broken.kml", "<kml><broken")
	subDir := filepath.Join(dir, "Tracks")
	if err := os.Mkdir(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	raw, err := a.LoadTrackPaths(mustJSON([]string{goodKML, upperGPX, txtFile, badKML, subDir}))
	if err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 5 {
		t.Fatalf("应返回 5 项，得到 %d", len(items))
	}
	// good.kml / upper.GPX 成功（有 geojson 无 error）
	for i, want := range []string{"good.kml", "upper.GPX"} {
		if items[i]["name"] != want {
			t.Errorf("第 %d 项名称错误: %v", i, items[i]["name"])
		}
		if items[i]["error"] != nil || items[i]["geojson"] == nil {
			t.Errorf("第 %d 项应成功: %+v", i, items[i])
		}
	}
	// notes.txt 扩展名拒绝
	if items[2]["error"] == nil || !strings.Contains(items[2]["error"].(string), "不支持") {
		t.Errorf("txt 应报不支持: %+v", items[2])
	}
	// broken.kml 解析失败保留 name+error
	if items[3]["name"] != "broken.kml" || items[3]["error"] == nil {
		t.Errorf("broken.kml 应保留错误项: %+v", items[3])
	}
	// 目录拒绝（不递归）
	if items[4]["error"] == nil || !strings.Contains(items[4]["error"].(string), "目录") {
		t.Errorf("目录应明确拒绝: %+v", items[4])
	}
}

// 不存在的路径 → 读取失败项
func TestLoadTrackPathsMissing(t *testing.T) {
	a := &App{}
	it := a.loadTrackPathItem(filepath.Join(t.TempDir(), "nope.kml"))
	if it["error"] == nil || !strings.Contains(it["error"].(string), "读取失败") {
		t.Errorf("缺失文件应报读取失败: %+v", it)
	}
}

// 目录名为 x.kml 时优先报目录错误（不误导为扩展名问题）
func TestLoadTrackPathsDirWithKMLName(t *testing.T) {
	a := &App{}
	d := filepath.Join(t.TempDir(), "fake.kml")
	if err := os.Mkdir(d, 0755); err != nil {
		t.Fatal(err)
	}
	it := a.loadTrackPathItem(d)
	if it["error"] == nil || !strings.Contains(it["error"].(string), "目录") {
		t.Errorf("目录应报目录错误: %+v", it)
	}
}

// 空列表返回空数组
func TestLoadTrackPathsEmpty(t *testing.T) {
	a := &App{}
	raw, err := a.LoadTrackPaths("[]")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(raw) != "[]" {
		t.Errorf("空输入应返回 []，得到 %q", raw)
	}
}
