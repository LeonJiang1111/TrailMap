package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func chunkDataURL(t *testing.T, size int, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = []byte{c.R, c.G, c.B, c.A}[i%4]
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// TestExportStitch 2×2 块拼接：校验输出尺寸与四角色块。
func TestExportStitch(t *testing.T) {
	a := NewApp("", nil, "")
	id, err := a.BeginExport(2048, 2048)
	if err != nil {
		t.Fatal(err)
	}
	colors := []struct {
		x, y int
		c    color.RGBA
	}{
		{0, 0, color.RGBA{255, 0, 0, 255}},         // 左上 红
		{1024, 0, color.RGBA{0, 255, 0, 255}},      // 右上 绿
		{0, 1024, color.RGBA{0, 0, 255, 255}},      // 左下 蓝
		{1024, 1024, color.RGBA{255, 255, 0, 255}}, // 右下 黄
	}
	for _, ch := range colors {
		if err := a.ExportChunk(id, ch.x, ch.y, chunkDataURL(t, 1024, ch.c)); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "stitch.png")
	path, err := a.FinishExport(id, out) // 绝对路径直接写盘，不弹对话框
	if err != nil {
		t.Fatal(err)
	}
	if path != out {
		t.Errorf("返回路径 %q, 期望 %q", path, out)
	}

	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 2048 || img.Bounds().Dy() != 2048 {
		t.Fatalf("输出尺寸 %v, 期望 2048x2048", img.Bounds())
	}
	for i, ch := range colors {
		// 每块中心取样
		got := img.At(ch.x+512, ch.y+512)
		r, g, b, _ := got.RGBA()
		if uint8(r>>8) != ch.c.R || uint8(g>>8) != ch.c.G || uint8(b>>8) != ch.c.B {
			t.Errorf("块 %d 中心像素 = (%d,%d,%d), 期望 %v", i, r>>8, g>>8, b>>8, ch.c)
		}
	}
}

// TestExportChunkNegativeOffset 负偏移块应被裁剪且不 panic（边缘块重叠外扩）。
func TestExportChunkNegativeOffset(t *testing.T) {
	a := NewApp("", nil, "")
	id, err := a.BeginExport(512, 512)
	if err != nil {
		t.Fatal(err)
	}
	// 300 大的块画到 (-256,-256)：仅 x,y∈[0,44) 落在画布内
	err = a.ExportChunk(id, -256, -256, chunkDataURL(t, 300, color.RGBA{9, 9, 9, 255}))
	if err != nil {
		t.Fatal(err)
	}
	s, _ := a.getSession(id)
	if got := s.img.At(0, 0); got != (color.RGBA{9, 9, 9, 255}) {
		t.Errorf("(0,0) 像素 = %v", got)
	}
	if got := s.img.At(100, 100); got != (color.RGBA{0, 0, 0, 0}) {
		t.Errorf("(100,100) 应为空白, 得到 %v", got)
	}
	a.CancelExport(id)
	if _, err := a.getSession(id); err == nil {
		t.Error("CancelExport 后会话应已释放")
	}
}

func TestExportLimits(t *testing.T) {
	a := NewApp("", nil, "")
	if _, err := a.BeginExport(40000, 100); err == nil {
		t.Error("边长超限应报错")
	}
	if _, err := a.BeginExport(15000, 15000); err == nil {
		t.Error("总像素超限应报错")
	}
	if _, err := a.BeginExport(0, 100); err == nil {
		t.Error("零尺寸应报错")
	}
	if err := a.ExportChunk("nope", 0, 0, "data:image/png;base64,"); err == nil {
		t.Error("未知会话应报错")
	}
}

// TestExportPointsFile 导出点位：绝对路径直接写盘；KML/GPX 只含点位、不含线段。
func TestExportPointsFile(t *testing.T) {
	a := NewApp("", nil, "")
	fc := `{"type":"FeatureCollection","features":[` +
		`{"type":"Feature","geometry":{"type":"Point","coordinates":[113.1,23.2,520]},"properties":{"name":"CP1"}},` +
		`{"type":"Feature","geometry":{"type":"Point","coordinates":[113.2,23.3]},"properties":{"name":"CP2","hidden":true}}` +
		`]}`
	dir := t.TempDir()

	kmlPath := filepath.Join(dir, "点位.kml")
	if _, err := a.ExportPoints(kmlPath, fc, "kml"); err != nil {
		t.Fatal(err)
	}
	kml, err := os.ReadFile(kmlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(kml, []byte("<Point><coordinates>113.1,23.2,520</coordinates></Point>")) {
		t.Error("KML 缺少点位 CP1")
	}
	if !bytes.Contains(kml, []byte("<name>CP2</name>")) {
		t.Error("KML 缺少点位 CP2（隐藏点也应导出）")
	}
	if bytes.Contains(kml, []byte("<LineString>")) {
		t.Error("KML 不应含线段")
	}

	gpxPath := filepath.Join(dir, "点位.gpx")
	if _, err := a.ExportPoints(gpxPath, fc, "gpx"); err != nil {
		t.Fatal(err)
	}
	gpx, err := os.ReadFile(gpxPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(gpx, []byte(`<wpt lat="23.2" lon="113.1">`)) {
		t.Error("GPX 缺少 wpt CP1")
	}
	if bytes.Contains(gpx, []byte("<trk>")) {
		t.Error("GPX 不应含轨迹")
	}
}

// TestExportLegendTopRight 图例应贴在右上角（带边距），且不影响左下区域。
func TestExportLegendTopRight(t *testing.T) {
	a := NewApp("", nil, "")
	const w, h = 2000, 1200
	id, err := a.BeginExport(w, h)
	if err != nil {
		t.Fatal(err)
	}
	// 画布先铺浅灰，便于区分叠加结果
	_ = a.ExportChunk(id, 0, 0, chunkDataURL(t, w, color.RGBA{200, 200, 200, 255}))
	// 图例：纯红 300×300
	_ = a.ExportLegend(id, chunkDataURL(t, 300, color.RGBA{255, 0, 0, 255}))

	s, err := a.getSession(id)
	if err != nil {
		t.Fatal(err)
	}
	margin := h / 50
	if margin < 12 {
		margin = 12
	} else if margin > 48 {
		margin = 48
	}
	// 图例区中心应为红色
	p := s.img.RGBAAt(w-margin-150, margin+100)
	if p.R < 250 || p.G > 10 || p.B > 10 {
		t.Errorf("右上角未贴图例: %v", p)
	}
	// 图例左侧 1px 外应仍是灰底
	left := s.img.RGBAAt(w-margin-301, margin+100)
	if left.R < 190 || left.G < 190 || left.B < 190 {
		t.Errorf("图例不应覆盖到左侧: %v", left)
	}
	// 左下角不受影响
	if q := s.img.RGBAAt(10, h-10); q.R < 190 || q.G < 190 {
		t.Errorf("非图例区域被改动: %v", q)
	}
}

func TestExportAttributionBottomLeft(t *testing.T) {
	a := NewApp("", nil, "")
	const w, h = 2000, 1200
	id, err := a.BeginExport(w, h)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.ExportChunk(id, 0, 0, chunkDataURL(t, w, color.RGBA{200, 200, 200, 255}))
	if err := a.ExportAttribution(id, chunkDataURL(t, 300, color.RGBA{255, 0, 0, 255})); err != nil {
		t.Fatal(err)
	}
	s, err := a.getSession(id)
	if err != nil {
		t.Fatal(err)
	}
	margin := h / 50
	p := s.img.RGBAAt(margin+100, h-margin-150)
	if p.R < 250 || p.G > 10 || p.B > 10 {
		t.Errorf("左下角未贴数据来源署名: %v", p)
	}
	if q := s.img.RGBAAt(w-10, 10); q.R < 190 || q.G < 190 {
		t.Errorf("署名不应覆盖右上区域: %v", q)
	}
}
