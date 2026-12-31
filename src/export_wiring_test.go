package main

import (
	"os"
	"path/filepath"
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
	for _, frag := range []string{
		"row.dataset.entryId = e.id",
		`document.querySelector(` + "`#export-tracks-list .exp-row[data-entry-id=\"${e.id}\"]`" + `)`,
		"setStatus('所选内容没有可导出的线段或点位', 'warn')",
	} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("顶栏导出选中项与条目关联缺少 %q", frag)
		}
	}
	if strings.Contains(string(js), "confirm(") {
		t.Error("导出不应使用 Wails WebView 不可靠的原生 confirm")
	}
	if got := strings.Count(string(js), "await confirmPhotoExport(format, fc)"); got != 2 {
		t.Errorf("两个导出入口应共用照片策略，实际调用 %d 处", got)
	}
	for _, frag := range []string{
		"function remotePhotoURL(f)",
		"format === 'gpx') return !!photoPathOf(f) || !!remotePhotoURL(f)",
		"format === 'kml') return !!photoPathOf(f) && !remotePhotoURL(f)",
		"props.photoUrl = r.photoUrl",
		"已保留 ${remoteCount} 个远程照片 URL",
	} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("远程/本地照片导出策略缺少 %q", frag)
		}
	}
	for _, id := range []string{"fmt-kml", "fmt-gpx", "fmt-kmz", "fmt-cancel", "exp-kml", "exp-gpx", "exp-kmz", "exp-cancel", "export-photo-confirm-ok", "export-photo-confirm-cancel"} {
		if !strings.Contains(string(html), `id="`+id+`" type="button"`) {
			t.Errorf("导出按钮 %s 应显式声明 type=button", id)
		}
	}
}

func TestExportTrackWritesKMLAndGPX(t *testing.T) {
	const geojson = `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"name":"5K","_kmlLineColor":"#123456"},"geometry":{"type":"LineString","coordinates":[[113,23],[114,24]]}}]}`
	for _, format := range []string{"kml", "gpx"} {
		t.Run(format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "export."+format)
			got, err := NewApp("", nil, "").ExportTrack(path, geojson, format)
			if err != nil {
				t.Fatal(err)
			}
			if got != path {
				t.Fatalf("导出路径 = %q，期望 %q", got, path)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			marker := "<LineString>"
			if format == "gpx" {
				marker = "<trk>"
			}
			if !strings.Contains(string(data), marker) || !strings.Contains(string(data), "5K") {
				t.Fatalf("导出文件缺少轨迹内容：%s", data)
			}
		})
	}
}
