package main

import (
	"os"
	"strings"
	"testing"
)

func TestExportEntryTrackWiring(t *testing.T) {
	js, err := os.ReadFile("frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "async function exportEntryTrack(format) {\n  try {") {
		t.Error("导出全过程应包含异常捕获，避免按钮静默失败")
	}
	for _, frag := range []string{"buildExportFC()", "App.ExportTrack", "App.ExportPoints", "setStatus('导出失败: '"} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("导出调用链缺少 %q", frag)
		}
	}
	html, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "async function exportTracksGo(format) {\n  try {") {
		t.Error("顶栏导出线路全过程应包含异常捕获")
	}
	for _, id := range []string{"fmt-kml", "fmt-gpx", "fmt-kmz", "fmt-cancel", "exp-kml", "exp-gpx", "exp-kmz", "exp-cancel"} {
		if !strings.Contains(string(html), `id="`+id+`" type="button"`) {
			t.Errorf("导出按钮 %s 应显式声明 type=button", id)
		}
	}
}
