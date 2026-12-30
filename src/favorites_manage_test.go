package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateFavDir(t *testing.T) {
	a, root := favTestApp(t)
	// 根下创建
	rel, err := a.CreateFavDir("", "赛事2026")
	if err != nil {
		t.Fatal(err)
	}
	if rel != "赛事2026" {
		t.Errorf("rel 错误: %q", rel)
	}
	// 子目录
	rel2, err := a.CreateFavDir("赛事2026", "30K")
	if err != nil {
		t.Fatal(err)
	}
	if rel2 != filepath.Join("赛事2026", "30K") {
		t.Errorf("子目录 rel 错误: %q", rel2)
	}
	if st, err := os.Stat(filepath.Join(root, "赛事2026", "30K")); err != nil || !st.IsDir() {
		t.Errorf("子目录未创建: %v", err)
	}
	// 非法名称逐项
	for name, want := range map[string]string{
		"":       "不能为空",
		"   ":    "不能为空",
		"a/b":    "不能包含",
		`a\b`:    "不能包含",
		"..":     "不能包含 ..",
		"a..b":   "不能包含 ..",
		"bad|x":  "非法字符",
		"bad?x":  "非法字符",
		".":      "点和空格",
		"赛事2026": "已存在同名",
	} {
		if _, err := a.CreateFavDir("", name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("名称 %q 应拒绝（含 %q）: %v", name, want, err)
		}
	}
}

func TestMoveFavEntry(t *testing.T) {
	a, root := favTestApp(t)
	os.MkdirAll(filepath.Join(root, "sub"), 0755)
	os.WriteFile(filepath.Join(root, "a.kml"), []byte(testKML), 0644)
	// 移动到子目录
	rel, err := a.MoveFavEntry("a.kml", "sub")
	if err != nil {
		t.Fatal(err)
	}
	if rel != filepath.Join("sub", "a.kml") {
		t.Errorf("新 rel 错误: %q", rel)
	}
	if _, err := os.Stat(filepath.Join(root, "a.kml")); !os.IsNotExist(err) {
		t.Error("源文件应已移动")
	}
	// 同目录无操作
	if _, err := a.MoveFavEntry(filepath.Join("sub", "a.kml"), "sub"); err == nil {
		t.Error("同目录应报无操作")
	}
	// 目标同名拒绝不覆盖
	os.WriteFile(filepath.Join(root, "b.kml"), []byte(testKML), 0644)
	os.WriteFile(filepath.Join(root, "sub", "b.kml"), []byte("other"), 0644)
	if _, err := a.MoveFavEntry("b.kml", "sub"); err == nil || !strings.Contains(err.Error(), "同名") {
		t.Errorf("同名应拒绝: %v", err)
	}
	// 目录拒绝
	if _, err := a.MoveFavEntry("sub", ""); err == nil {
		t.Error("移动目录应拒绝")
	}
	// 穿越拒绝
	if _, err := a.MoveFavEntry("../evil.kml", "sub"); err == nil {
		t.Error("应拒绝穿越")
	}
	if _, err := a.MoveFavEntry("a.kml", "../evil"); err == nil {
		t.Error("应拒绝目标穿越")
	}
}

func TestCopyIntoFavorites(t *testing.T) {
	a, root := favTestApp(t)
	os.MkdirAll(filepath.Join(root, "inbox"), 0755)
	extDir := t.TempDir()
	src1 := writeTemp(t, extDir, "外部A.kml", testKML)
	src2 := writeTemp(t, extDir, "外部A.GPX", testKML)
	txt := writeTemp(t, extDir, "n.txt", "x")
	link := filepath.Join(extDir, "link.kml")
	os.Symlink(src1, link)
	sub := filepath.Join(extDir, "dirsrc")
	os.Mkdir(sub, 0755)

	raw, err := a.CopyIntoFavorites(mustJSON([]string{src1, src1, src2, txt, link, sub}), "inbox")
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		OK    int `json:"ok"`
		Items []struct {
			Name  string `json:"name"`
			Rel   string `json:"rel"`
			Error string `json:"error"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.OK != 3 {
		t.Errorf("应成功 3 个（两个同名 kml -2 化 + gpx），得到 %d", resp.OK)
	}
	// 重名自动 -2，扩展保留
	rels := map[string]bool{}
	for _, it := range resp.Items {
		if it.Rel != "" {
			rels[it.Rel] = true
		}
	}
	if !rels[filepath.Join("inbox", "外部A.kml")] || !rels[filepath.Join("inbox", "外部A-2.kml")] || !rels[filepath.Join("inbox", "外部A.GPX")] {
		t.Errorf("复制结果错误: %v", rels)
	}
	// 源文件仍在（只复制不删除）
	if _, err := os.Stat(src1); err != nil {
		t.Error("源文件不应被删除")
	}
	// txt / symlink / 目录逐项拒绝
	if resp.Items[3].Error == "" || resp.Items[4].Error == "" || resp.Items[5].Error == "" {
		t.Errorf("txt/symlink/目录应拒绝: %+v", resp.Items)
	}
	// 目标目录穿越
	if _, err := a.CopyIntoFavorites(mustJSON([]string{src1}), "../evil"); err == nil {
		t.Error("应拒绝目标穿越")
	}
}

func TestDeleteFav(t *testing.T) {
	a, root := favTestApp(t)
	os.MkdirAll(filepath.Join(root, "empty", "inner"), 0755)
	os.WriteFile(filepath.Join(root, "f.kml"), []byte(testKML), 0644)
	// 文件删除
	if _, err := a.DeleteFavFile("f.kml"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "f.kml")); !os.IsNotExist(err) {
		t.Error("文件应已删除")
	}
	// 文件删除目标是目录 → 拒绝
	if _, err := a.DeleteFavFile("empty"); err == nil {
		t.Error("DeleteFavFile 目录应拒绝")
	}
	// 空目录删除（inner 真空）
	if _, err := a.DeleteFavDir(filepath.Join("empty", "inner")); err != nil {
		t.Errorf("空目录应可删除: %v", err)
	}
	// 非空目录拒绝（empty 现在空了？inner 已删 → empty 空）
	os.WriteFile(filepath.Join(root, "empty", "x.kml"), []byte(testKML), 0644)
	if _, err := a.DeleteFavDir("empty"); err == nil || !strings.Contains(err.Error(), "非空") {
		t.Errorf("非空目录应拒绝: %v", err)
	}
	// 根目录拒删
	if _, err := a.DeleteFavDir(""); err == nil {
		t.Error("根目录应拒删")
	}
	// 穿越拒绝
	if _, err := a.DeleteFavDir("../evil"); err == nil {
		t.Error("应拒绝穿越")
	}
	// symlink 源扫描不跟随已在树测试覆盖；删除 symlink 文件按普通文件处理
	os.Symlink(filepath.Join(root, "empty", "x.kml"), filepath.Join(root, "link.kml"))
	if _, err := a.DeleteFavFile("link.kml"); err != nil {
		t.Errorf("删除 symlink 文件本身应允许: %v", err)
	}
}
