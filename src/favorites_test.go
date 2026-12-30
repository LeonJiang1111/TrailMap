package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trail_map/internal/config"
	"trail_map/internal/track"
)

func favTestApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.FavoritesDir = filepath.Join(dir, "favs")
	return &App{cfg: cfg}, cfg.FavoritesDir
}

func TestDefaultFavoritesDir(t *testing.T) {
	d := DefaultFavoritesDir()
	if d == "" || filepath.Base(d) != "trailmap" {
		t.Errorf("默认收藏目录应为 …/trailmap，得到 %q", d)
	}
	if !filepath.IsAbs(d) {
		t.Errorf("默认收藏目录应为绝对路径: %q", d)
	}
}

func TestFavoritesTreeScan(t *testing.T) {
	a, root := favTestApp(t)
	// 结构：root/z 目录（含 b.kml、a 子目录/c.gpx）、root/A 目录、root/m.kml、root/x.txt、root/.hidden
	os.MkdirAll(filepath.Join(root, "z", "a"), 0755)
	os.MkdirAll(filepath.Join(root, "A"), 0755)
	os.WriteFile(filepath.Join(root, "z", "b.kml"), []byte(testKML), 0644)
	os.WriteFile(filepath.Join(root, "z", "a", "c.GPX"), []byte(testKML), 0644)
	os.WriteFile(filepath.Join(root, "m.kml"), []byte(testKML), 0644)
	os.WriteFile(filepath.Join(root, "x.txt"), []byte("no"), 0644)
	os.WriteFile(filepath.Join(root, ".hidden.kml"), []byte(testKML), 0644)
	// symlink 循环：loop -> root
	os.Symlink(root, filepath.Join(root, "loop"))

	raw, err := a.FavoritesTree()
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Dir  string    `json:"dir"`
		Tree []FavNode `json:"tree"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Dir != root {
		t.Errorf("dir 字段错误: %q", resp.Dir)
	}
	// 根：目录优先（A、z），文件随后（m.kml）；无 txt/.hidden/loop
	names := []string{}
	for _, n := range resp.Tree {
		names = append(names, n.Name)
	}
	want := []string{"A", "z", "m.kml"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("根层排序/过滤错误: %v", names)
	}
	z := resp.Tree[1]
	if !z.Dir || len(z.Children) != 2 || z.Children[0].Name != "a" || z.Children[1].Name != "b.kml" {
		t.Errorf("z 子树错误: %+v", z)
	}
	if z.Children[0].Children[0].Rel != filepath.Join("z", "a", "c.GPX") {
		t.Errorf("嵌套 rel 错误: %+v", z.Children[0].Children[0])
	}
}

func TestLoadFavorite(t *testing.T) {
	a, root := favTestApp(t)
	os.MkdirAll(filepath.Join(root, "sub"), 0755)
	os.WriteFile(filepath.Join(root, "sub", "t.kml"), []byte(testKML), 0644)
	raw, err := a.LoadFavorite(filepath.Join("sub", "t.kml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"geojson"`) || !strings.Contains(raw, `"A"`) {
		t.Errorf("加载结果异常: %s", raw[:min(120, len(raw))])
	}
	// 穿越/绝对路径拒绝
	if _, err := a.LoadFavorite("../outside.kml"); err == nil {
		t.Error("应拒绝 ../ 穿越")
	}
	if _, err := a.LoadFavorite(filepath.Join(root, "sub", "t.kml")); err == nil {
		t.Error("应拒绝绝对路径")
	}
	// Clean 后仍在目录内的合法形式允许（sub/../sub/t.kml → sub/t.kml）
	if _, err := a.LoadFavorite(filepath.Join("sub", "..", "sub", "t.kml")); err != nil {
		t.Errorf("合法归一化路径不应拒绝: %v", err)
	}
}

func TestSaveFavorite(t *testing.T) {
	a, _ := favTestApp(t)
	fc := &track.FeatureCollection{Type: "FeatureCollection", Features: []track.Feature{{
		Type:       "Feature",
		Geometry:   map[string]any{"type": "Point", "coordinates": []any{113.0, 24.0, 100.0}},
		Properties: map[string]any{"name": "P1"},
	}}}
	geo, err := fc.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	// 非法字符清理 + 去扩展名（拆分条目名 "文件.gpx:15K" 中段扩展名也去除）
	rel, err := a.SaveFavorite(string(geo), `2026云开山.gpx:15K/比赛`, "")
	if err != nil {
		t.Fatal(err)
	}
	if rel != "2026云开山-15K-比赛.kml" {
		t.Errorf("文件名清理错误: %q", rel)
	}
	// 落盘且可解析回（KML 有效）
	if _, err := a.LoadFavorite(rel); err != nil {
		t.Errorf("保存的收藏应可重新解析: %v", err)
	}
	// 重名不覆盖：-2
	rel2, err := a.SaveFavorite(string(geo), `2026云开山.gpx:15K/比赛`, "")
	if err != nil {
		t.Fatal(err)
	}
	if rel2 != "2026云开山-15K-比赛-2.kml" {
		t.Errorf("重名应自动 -2: %q", rel2)
	}
	// 子目录保存（自动创建）
	rel3, err := a.SaveFavorite(string(geo), "X", "子目录A")
	if err != nil {
		t.Fatal(err)
	}
	if rel3 != filepath.Join("子目录A", "X.kml") {
		t.Errorf("子目录保存错误: %q", rel3)
	}
	// 穿越拒绝
	if _, err := a.SaveFavorite(string(geo), "X", "../evil"); err == nil {
		t.Error("应拒绝子目录穿越")
	}
}

// 收藏目录配置：可设置；空值回退默认目录并自动创建
func TestFavoritesDirConfig(t *testing.T) {
	c := config.Default()
	c.FavoritesDir = filepath.Join(t.TempDir(), "自定义收藏")
	if c.FavoritesDir == "" {
		t.Error("FavoritesDir 应可设置")
	}
	// 空值回退默认目录（自动创建）
	a := &App{cfg: config.Default()}
	d, err := a.favoritesDir()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(d) != "trailmap" {
		t.Errorf("空配置应回退默认目录: %q", d)
	}
	if st, err := os.Stat(d); err != nil || !st.IsDir() {
		t.Errorf("默认目录应自动创建: %v", err)
	}
}
