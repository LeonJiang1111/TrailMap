package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// 前端必须提供双击行内改名 + 样式弹窗备用入口，且改名要联动线要素/点位归属/会话缓存。
func TestRenameStaticWiring(t *testing.T) {
	js, err := os.ReadFile("frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"function applyEntryName(",
		"function beginRenameEntry(",
		"lastNameClick.id === e.id", // 侧栏选中会重排，不能用 dblclick 事件
		"nameClickTimer",            // 单击延迟执行，给第二次点击留出窗口
		"function addPickMarker(",
		"el.appendChild(x);",
		"if (!renamed) {", // 未改名/失焦时必须重绘，避免名字栏留空
		"isNew: true, tracks: []", // 新增行必须带归属数组，否则渲染「归属轨迹」列时抛异常、行看不到
		"if (!Array.isArray(row.tracks)) row.tracks = [];", // 渲染兜底
		"function scrollEditRowsToEnd(",                       // 新增行自动滚到可视区
		"if (m && !m.__dataReady) {",                         // 样式未就绪时别 addSource，避免打断缓存恢复（isStyleLoaded 会等瓦片，改用 load 事件标记）
		"f.properties.name = finalName",
		"tr[i] === oldTrack",
		"name: e.isMarker ? '' : childDisplayName(e)",
	} {
		if !strings.Contains(string(js), want) {
			t.Errorf("app.js 缺少重命名关键逻辑: %q", want)
		}
	}
	html, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	// 双击行内改名 + 样式弹窗名称入口两条路径都要可用
	if !strings.Contains(string(html), `id="style-name"`) {
		t.Error("样式弹窗应包含名称输入框（方案一）")
	}
	for _, want := range []string{
		"'style-name': 'line'", // 名称行只对线段条目显示
		"名称及样式设置",              // 色块提示与弹窗标题
	} {
		if !strings.Contains(string(js), want) {
			t.Errorf("app.js 缺少样式弹窗改名接线: %q", want)
		}
	}
}

// 会话缓存清单必须能保存子线重命名（重启后还原）。
func TestPinChildNameRoundTrip(t *testing.T) {
	c := PinChild{Key: "trk:50K", Name: "50公里组"}
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"name":"50公里组"`) {
		t.Errorf("PinChild 未序列化 name: %s", data)
	}
	var back PinChild
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Name != "50公里组" || back.Key != "trk:50K" {
		t.Errorf("PinChild 回读错误: %+v", back)
	}
}
