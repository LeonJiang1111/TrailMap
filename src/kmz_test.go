package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trail_map/internal/track"
)

// writeTestJPEG 生成一张测试用 JPEG 到指定路径。
func writeTestJPEG(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = []byte{c.R, c.G, c.B, c.A}[i%4]
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, nil); err != nil {
		t.Fatal(err)
	}
}

func pointFeat(lng, lat float64, name, photo string) map[string]any {
	return map[string]any{
		"type":       "Feature",
		"geometry":   map[string]any{"type": "Point", "coordinates": []float64{lng, lat}},
		"properties": map[string]any{"name": name, "photo": photo},
	}
}

func fcJSON(feats ...map[string]any) string {
	b, _ := json.Marshal(map[string]any{"type": "FeatureCollection", "features": feats})
	return string(b)
}

func readKMZ(t *testing.T, path string) (docKML string, files map[string][]byte) {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	files = map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name == "doc.kml" {
			docKML = string(b)
		} else {
			files[f.Name] = b
		}
	}
	return
}

// TestExportKMZRoundTrip KMZ 写出 → 读回：照片引用、内容一致、photo 释放为绝对路径。
func TestExportKMZRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TRAILMAP_KMZ_PHOTOS_DIR", filepath.Join(dir, "kmz-photos"))
	a := NewApp("", nil, "")
	p1 := filepath.Join(dir, "山顶.jpg")
	p2 := filepath.Join(dir, "营地.jpg")
	writeTestJPEG(t, p1, 200, 100, color.RGBA{255, 0, 0, 255})
	writeTestJPEG(t, p2, 100, 200, color.RGBA{0, 255, 0, 255})

	fc := fcJSON(
		pointFeat(113.1, 23.1, "A", p1),
		pointFeat(113.2, 23.2, "B", p2),
		pointFeat(113.3, 23.3, "C", ""), // 无照片点位
	)
	kmzPath := filepath.Join(dir, "out.kmz")
	raw, err := a.ExportKMZ(kmzPath, fc)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Path    string `json:"path"`
		Skipped []struct {
			Photo string `json:"photo"`
		} `json:"skipped"`
	}
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		t.Fatal(err)
	}
	if res.Path != kmzPath || len(res.Skipped) != 0 {
		t.Fatalf("导出结果异常: %s", raw)
	}
	doc, files := readKMZ(t, kmzPath)
	if doc == "" {
		t.Fatal("KMZ 缺少 doc.kml")
	}
	if !strings.Contains(doc, "<href>files/山顶.jpg</href>") || !strings.Contains(doc, "<href>files/营地.jpg</href>") {
		t.Errorf("doc.kml 缺少照片引用:\n%s", doc)
	}
	if strings.Count(doc, "<IconStyle>") != 2 {
		t.Errorf("IconStyle 应只出现在 2 个带照片点位上，实际: %d", strings.Count(doc, "<IconStyle>"))
	}
	if len(files) != 2 {
		t.Fatalf("KMZ 应有 2 个照片文件，实际 %d", len(files))
	}

	// 读回：解析 → photo 释放为绝对路径且文件存在
	item := a.loadTrackItem(kmzPath)
	if item["error"] != nil {
		t.Fatalf("KMZ 读回失败: %v", item["error"])
	}
	gj, _ := json.Marshal(item["geojson"])
	var back track.FeatureCollection
	if err := json.Unmarshal(gj, &back); err != nil {
		t.Fatal(err)
	}
	photoCount := 0
	for _, f := range back.Features {
		p, _ := f.Properties["photo"].(string)
		if p == "" {
			continue
		}
		photoCount++
		if !filepath.IsAbs(p) {
			t.Errorf("photo 应改写为绝对路径: %q", p)
		}
		if _, err := os.Stat(p); err != nil {
			t.Errorf("释放的照片不存在: %s", p)
		}
	}
	if photoCount != 2 {
		t.Errorf("读回应有 2 个带照片点位，实际 %d", photoCount)
	}
}

// TestExportKMZDuplicateNames zip 内重名照片加序号去重。
func TestExportKMZDuplicateNames(t *testing.T) {
	dir := t.TempDir()
	d1 := filepath.Join(dir, "a")
	d2 := filepath.Join(dir, "b")
	os.MkdirAll(d1, 0o755)
	os.MkdirAll(d2, 0o755)
	p1 := filepath.Join(d1, "same.jpg")
	p2 := filepath.Join(d2, "same.jpg")
	writeTestJPEG(t, p1, 10, 10, color.RGBA{255, 0, 0, 255})
	writeTestJPEG(t, p2, 10, 10, color.RGBA{0, 0, 255, 255})

	a := NewApp("", nil, "")
	kmzPath := filepath.Join(dir, "dup.kmz")
	if _, err := a.ExportKMZ(kmzPath, fcJSON(
		pointFeat(1, 1, "A", p1), pointFeat(2, 2, "B", p2))); err != nil {
		t.Fatal(err)
	}
	doc, files := readKMZ(t, kmzPath)
	if len(files) != 2 {
		t.Fatalf("重名照片应各保留一份，实际 %d 个", len(files))
	}
	if files["files/same.jpg"] == nil || files["files/same_2.jpg"] == nil {
		t.Errorf("重名应加序号去重: %v", keysOf(files))
	}
	if !strings.Contains(doc, "files/same_2.jpg") {
		t.Error("doc.kml 应引用去重后的 same_2.jpg")
	}
	if bytes.Equal(files["files/same.jpg"], files["files/same_2.jpg"]) {
		t.Error("两份重名照片内容不应相同")
	}
}

func keysOf(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestExportKMZNoPhoto 无照片点位：doc.kml 无 IconStyle，zip 无 files/。
func TestExportKMZNoPhoto(t *testing.T) {
	dir := t.TempDir()
	a := NewApp("", nil, "")
	kmzPath := filepath.Join(dir, "nophoto.kmz")
	if _, err := a.ExportKMZ(kmzPath, fcJSON(pointFeat(1, 1, "A", ""))); err != nil {
		t.Fatal(err)
	}
	doc, files := readKMZ(t, kmzPath)
	if strings.Contains(doc, "IconStyle") {
		t.Error("无照片点位不应产生 IconStyle")
	}
	if len(files) != 0 {
		t.Errorf("无照片不应有 files/ 条目: %v", keysOf(files))
	}
}

// TestExportKMZSkipped 照片文件不可读：跳过并在结果中提示。
func TestExportKMZSkipped(t *testing.T) {
	dir := t.TempDir()
	a := NewApp("", nil, "")
	kmzPath := filepath.Join(dir, "skip.kmz")
	raw, err := a.ExportKMZ(kmzPath, fcJSON(pointFeat(1, 1, "A", filepath.Join(dir, "不存在.jpg"))))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "skipped") || !strings.Contains(raw, "不存在.jpg") {
		t.Errorf("导出结果应提示跳过的照片: %s", raw)
	}
	doc, files := readKMZ(t, kmzPath)
	if strings.Contains(doc, "IconStyle") || len(files) != 0 {
		t.Error("读取失败的照片应跳过（无引用、无文件）")
	}
}

// TestPhotoThumb 缩略图：最长边 48 内、JPEG data URL；HEIC 报错。
func TestPhotoThumb(t *testing.T) {
	dir := t.TempDir()
	a := NewApp("", nil, "")
	p := filepath.Join(dir, "big.jpg")
	writeTestJPEG(t, p, 480, 240, color.RGBA{128, 64, 32, 255})
	url, err := a.PhotoThumb(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, "data:image/jpeg;base64,") {
		t.Fatal("缩略图应为 JPEG data URL")
	}
	raw, _ := base64Decode(strings.TrimPrefix(url, "data:image/jpeg;base64,"))
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 48 || img.Bounds().Dy() != 24 {
		t.Errorf("缩略图尺寸应为 48x24，实际 %v", img.Bounds())
	}
	if _, err := a.PhotoThumb(filepath.Join(dir, "x.heic")); err == nil ||
		!strings.Contains(err.Error(), "HEIC") {
		t.Error("HEIC 应明确报不支持预览")
	}
	if _, err := a.PhotoThumb(filepath.Join(dir, "missing.jpg")); err == nil {
		t.Error("缺失文件应报错")
	}
}

func base64Decode(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

// 两步路 KMZ：description img src（files/ 包内相对路径）走同一释放管线
func TestTwobuluKMZImgSrc(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TRAILMAP_KMZ_PHOTOS_DIR", filepath.Join(dir, "kmz-photos"))
	photo := filepath.Join(dir, "p1.jpg")
	writeTestJPEG(t, photo, 20, 20, colorWhite)
	photoData, _ := os.ReadFile(photo)
	// 手工构造 白云.kmz 结构：doc.kml + files/ 照片，img src 引用
	kml := `<?xml version="1.0"?><kml xmlns="http://www.opengis.net/kml/2.2"><Document>
<Placemark><name>20K</name><LineString><coordinates>113.0,23.0 113.1,23.1</coordinates></LineString></Placemark>
<Folder id="TbuluHisPointFolder"><name>标注点</name>
<Placemark><name>右转上台阶走土路</name>
<description><![CDATA[<div><img src="files/gerImage_x.jpg"/></div>]]></description>
<Point><coordinates>113.01,23.01</coordinates></Point></Placemark>
</Folder></Document></kml>`
	kmzPath := filepath.Join(dir, "白云.kmz")
	zf, err := os.Create(kmzPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w1, _ := zw.Create("doc.kml")
	w1.Write([]byte(kml))
	w2, _ := zw.Create("files/gerImage_x.jpg")
	w2.Write(photoData)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zf.Close()

	a := NewApp("", nil, "")
	item := a.loadTrackItem(kmzPath)
	if item["error"] != nil {
		t.Fatalf("两步路 KMZ 导入失败: %v", item["error"])
	}
	gj, _ := json.Marshal(item["geojson"])
	var back track.FeatureCollection
	json.Unmarshal(gj, &back)
	found := false
	for _, f := range back.Features {
		if f.Geometry["type"] != "Point" {
			continue
		}
		p, _ := f.Properties["photo"].(string)
		if p == "" {
			t.Fatal("img src 照片应提取并释放")
		}
		if !filepath.IsAbs(p) {
			t.Errorf("photo 应改写为绝对路径: %q", p)
		}
		data, err := os.ReadFile(p)
		if err != nil || len(data) != len(photoData) {
			t.Errorf("释放的照片内容不一致: %v", err)
		}
		found = true
	}
	if !found {
		t.Fatal("未解析到点位")
	}
}

// 远程 URL 照片：成功落地缓存，失败降级移除 photo；两种情况的 photoUrl 均保留供 KML 导出。
func TestRemotePhotoDownload(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TRAILMAP_KMZ_PHOTOS_DIR", filepath.Join(dir, "kmz-photos"))
	photo := filepath.Join(dir, "remote.jpg")
	writeTestJPEG(t, photo, 16, 16, colorWhite)
	photoData, _ := os.ReadFile(photo)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.jpg" {
			w.Write(photoData)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	kml := `<?xml version="1.0"?><kml xmlns="http://www.opengis.net/kml/2.2"><Document>
<Placemark><name>好照片</name>
<description><![CDATA[<img src="` + srv.URL + `/ok.jpg"/>]]></description>
<Point><coordinates>113.01,23.01</coordinates></Point></Placemark>
<Placemark><name>坏照片</name>
<description><![CDATA[<img src="` + srv.URL + `/missing.jpg"/>]]></description>
<Point><coordinates>113.02,23.02</coordinates></Point></Placemark>
</Document></kml>`
	kmlPath := writeTemp(t, dir, "踩线.kml", kml)
	a := NewApp("", nil, "")
	item := a.loadTrackItem(kmlPath)
	if item["error"] != nil {
		t.Fatalf("导入失败: %v", item["error"])
	}
	if item["photoDownloadFails"].(float64) != 1 {
		t.Errorf("应有 1 张下载失败: %v", item["photoDownloadFails"])
	}
	gj, _ := json.Marshal(item["geojson"])
	var back track.FeatureCollection
	json.Unmarshal(gj, &back)
	for _, f := range back.Features {
		name, _ := f.Properties["name"].(string)
		p, has := f.Properties["photo"]
		photoURL, _ := f.Properties["photoUrl"].(string)
		switch name {
		case "好照片":
			if photoURL != srv.URL+"/ok.jpg" {
				t.Errorf("下载后应保留原始远程 URL: %q", photoURL)
			}
			if !has {
				t.Error("好照片应下载成功")
			} else {
				dst := p.(string)
				data, err := os.ReadFile(dst)
				if err != nil || len(data) != len(photoData) {
					t.Errorf("下载内容不一致: %v", err)
				}
			}
		case "坏照片":
			if photoURL != srv.URL+"/missing.jpg" {
				t.Errorf("下载失败仍应保留原始远程 URL 供 KML 导出: %q", photoURL)
			}
			if has {
				t.Errorf("下载失败应移除 photo（静默降级）: %v", p)
			}
		}
	}
	// 缓存命中：再次导入同一文件不再下载（删服务器前先验证文件存在即可——直接用已生成缓存重跑）
	item2 := a.loadTrackItem(kmlPath)
	gj2, _ := json.Marshal(item2["geojson"])
	var back2 track.FeatureCollection
	json.Unmarshal(gj2, &back2)
	for _, f := range back2.Features {
		if f.Properties["name"] == "好照片" {
			if _, has := f.Properties["photo"]; !has {
				t.Error("缓存命中应保留 photo")
			}
		}
	}
}
