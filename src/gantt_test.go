package main

import (
	"encoding/json"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportTimeGanttWritesHTMLAndPNG(t *testing.T) {
	base := filepath.Join(t.TempDir(), timeGanttTitle)
	raw, err := (&App{}).ExportTimeGantt(base,
		"<!DOCTYPE html><title>"+timeGanttTitle+"</title>", chunkDataURL(t, 3, color.RGBA{R: 176, G: 30, B: 60, A: 255}))
	if err != nil {
		t.Fatal(err)
	}
	var paths map[string]string
	if err := json.Unmarshal([]byte(raw), &paths); err != nil {
		t.Fatal(err)
	}
	if paths["htmlPath"] != base+".html" || paths["pngPath"] != base+".png" {
		t.Fatalf("导出路径错误: %v", paths)
	}
	html, err := os.ReadFile(paths["htmlPath"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), timeGanttTitle) {
		t.Error("HTML 未保留甘特图标题")
	}
	f, err := os.Open(paths["pngPath"])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 3 || img.Bounds().Dy() != 3 {
		t.Errorf("PNG 尺寸为 %v，期望 3x3", img.Bounds())
	}
}

func TestTimeGanttPaths(t *testing.T) {
	for _, tc := range []struct{ in, html, png string }{
		{"甘特图", "甘特图.html", "甘特图.png"},
		{"甘特图.html", "甘特图.html", "甘特图.png"},
		{"甘特图.HTML", "甘特图.html", "甘特图.png"},
		{"甘特图.txt", "甘特图.html", "甘特图.png"},
	} {
		html, png := timeGanttPaths(tc.in)
		if html != tc.html || png != tc.png {
			t.Errorf("timeGanttPaths(%q) = %q, %q；期望 %q, %q", tc.in, html, png, tc.html, tc.png)
		}
	}
}

func TestTimeGanttFrontendWiring(t *testing.T) {
	js, err := os.ReadFile("frontend/gantt.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{
		"function timeGanttData(", "res.eliteClock", "res.cutoffClock", "res.planClock",
		"function buildTimeGanttSVG(", "class=\"passage-bar\"", "function buildTimeGanttHTML(",
		"function timeGanttPNGDataURL(", "canvas.toDataURL('image/png')",
		"🏃", "🚶", "👇", "关门参考时间", "gantt-tooltip", "mouseover", "pointermove", "activeBar === bar", "tip-note", "data-cutoff-label",
	} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("gantt.js 缺少甘特图关键逻辑: %q", frag)
		}
	}
	for _, stale := range []string{"建议关门时间", "最终关门", "（关门）", "绿色菱形", "plan-marker"} {
		if strings.Contains(string(js), stale) {
			t.Errorf("gantt.js 仍含旧标记或关门文案: %q", stale)
		}
	}
	html, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{`id="time-gantt"`, `生成甘特图`, `<script src="gantt.js"></script>`} {
		if !strings.Contains(string(html), frag) {
			t.Errorf("index.html 缺少甘特图接线: %q", frag)
		}
	}
	app, err := os.ReadFile("frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{
		"document.getElementById('time-gantt').disabled = !ok",
		"timeState.inputs = { startMin: sh * 60 + sm, cutoffMin, planMin }",
		"timeGanttData(state, e.name)", "ExportTimeGantt(TIME_GANTT_TITLE, html, pngDataURL)",
	} {
		if !strings.Contains(string(app), frag) {
			t.Errorf("app.js 缺少甘特图状态或导出接线: %q", frag)
		}
	}
}
