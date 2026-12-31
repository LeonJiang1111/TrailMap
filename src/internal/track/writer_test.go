package track

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadSampleFC(t *testing.T) *FeatureCollection {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "救援队点位.kml"))
	if err != nil {
		t.Skipf("示例 KML 不可用: %v", err)
	}
	fc, err := Parse(data, "救援队点位.kml")
	if err != nil {
		t.Fatal(err)
	}
	return fc
}

func countGeom(fc *FeatureCollection) (pts, lines, polys int) {
	for _, f := range fc.Features {
		switch f.Geometry["type"] {
		case "Point":
			pts++
		case "LineString":
			lines++
		case "Polygon":
			polys++
		}
	}
	return
}

// Round-trip: KML → FC → Write → Parse → FC，点数/线数/坐标/名称一致。
func TestRoundTripKML(t *testing.T) {
	fc := loadSampleFC(t)
	p0, l0, _ := countGeom(fc)

	out, err := Write(fc, "kml")
	if err != nil {
		t.Fatal(err)
	}
	fc2, err := Parse(out, "rt.kml")
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	p1, l1, _ := countGeom(fc2)
	if p0 != p1 || l0 != l1 {
		t.Fatalf("要素数不一致: 原 %d 点 %d 线, 回读 %d 点 %d 线", p0, l0, p1, l1)
	}
	// 首个点位坐标与名称一致
	a := fc.Features[0]
	b := fc2.Features[0]
	ca, cb := toFloats(a.Geometry["coordinates"]), toFloats(b.Geometry["coordinates"])
	if len(ca) != len(cb) {
		t.Fatalf("坐标维度不一致: %v vs %v", ca, cb)
	}
	for i := range ca {
		if ca[i] != cb[i] {
			t.Errorf("坐标不一致: %v vs %v", ca, cb)
			break
		}
	}
	if a.Properties["name"] != b.Properties["name"] {
		t.Errorf("名称不一致: %v vs %v", a.Properties["name"], b.Properties["name"])
	}
	// LineString 坐标逐点一致
	var la, lb []map[string]any
	for _, f := range fc.Features {
		if f.Geometry["type"] == "LineString" {
			la = append(la, f.Geometry)
		}
	}
	for _, f := range fc2.Features {
		if f.Geometry["type"] == "LineString" {
			lb = append(lb, f.Geometry)
		}
	}
	if len(la) != len(lb) {
		t.Fatalf("线数不一致")
	}
	ca2, cb2 := toFloatsList(la[0]["coordinates"]), toFloatsList(lb[0]["coordinates"])
	if len(ca2) != len(cb2) {
		t.Fatalf("线顶点数不一致: %d vs %d", len(ca2), len(cb2))
	}
	if ca2[0][0] != cb2[0][0] || ca2[len(ca2)-1][1] != cb2[len(cb2)-1][1] {
		t.Errorf("线首末点不一致")
	}
}

func TestRoundTripGPX(t *testing.T) {
	fc := loadSampleFC(t)
	p0, l0, _ := countGeom(fc)

	out, err := Write(fc, "gpx")
	if err != nil {
		t.Fatal(err)
	}
	fc2, err := Parse(out, "rt.gpx")
	if err != nil {
		t.Fatalf("GPX 回读失败: %v", err)
	}
	p1, l1, _ := countGeom(fc2)
	if p0 != p1 || l0 != l1 {
		t.Fatalf("要素数不一致: 原 %d 点 %d 线, 回读 %d 点 %d 线", p0, l0, p1, l1)
	}
	a := fc.Features[0]
	b := fc2.Features[0]
	ca, cb := toFloats(a.Geometry["coordinates"]), toFloats(b.Geometry["coordinates"])
	if ca[0] != cb[0] || ca[1] != cb[1] {
		t.Errorf("wpt 坐标不一致: %v vs %v", ca, cb)
	}
	if len(ca) >= 3 && (len(cb) < 3 || ca[2] != cb[2]) {
		t.Errorf("wpt 高程丢失: %v vs %v", ca, cb)
	}
	if a.Properties["name"] != b.Properties["name"] {
		t.Errorf("名称不一致")
	}
}

func TestWritePolygonKML(t *testing.T) {
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		feature(geom("Polygon", []any{[][]float64{{113, 23}, {114, 23}, {114, 24}, {113, 23}}}),
			map[string]any{"name": "面<测试>&"}),
	}}
	out, err := Write(fc, "kml")
	if err != nil {
		t.Fatal(err)
	}
	fc2, err := Parse(out, "p.kml")
	if err != nil {
		t.Fatal(err)
	}
	if _, l, p := countGeom(fc2); l != 0 || p != 1 {
		t.Fatalf("期望 1 个 Polygon, 得到 %d 线 %d 面", l, p)
	}
	if fc2.Features[0].Properties["name"] != "面<测试>&" {
		t.Errorf("XML 转义失败: %v", fc2.Features[0].Properties["name"])
	}
}

func TestWriteBadFormat(t *testing.T) {
	if _, err := Write(&FeatureCollection{}, "shp"); err == nil {
		t.Fatal("未知格式应报错")
	}
}

// v1.14.1：导出文件标注来源 TrailMap + 版本号；v1.20.0 起 GPX 只写 creator，
// 不再重复输出 <metadata><desc> 说明（KML/KMZ 仍保留 description）。
func TestExportSourceLabel(t *testing.T) {
	AppVersion = "9.9.9-test"
	defer func() { AppVersion = "" }()
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		feature(geom("Point", []float64{113.1, 23.1}), map[string]any{"name": "P1"}),
	}}
	gpx := string(WriteGPX(fc))
	if !strings.Contains(gpx, `creator="TrailMap 9.9.9-test"`) {
		t.Error("GPX 应含 creator 来源标注")
	}
	if strings.Contains(gpx, "<metadata") {
		t.Error("GPX 不应再输出 <metadata> 说明（creator 已含来源与版本）")
	}
	if strings.Contains(gpx, "本文件由 TrailMap") {
		t.Error("GPX 不应再输出「本文件由 … 导出」描述")
	}
	kml := string(WriteKML(fc))
	if !strings.Contains(kml, "<description>本文件由 TrailMap 9.9.9-test 导出</description>") {
		t.Error("KML 应含 Document description 来源标注")
	}
	kmzDoc := string(WriteKMZDoc(fc, nil))
	if !strings.Contains(kmzDoc, "本文件由 TrailMap 9.9.9-test 导出") {
		t.Error("KMZ doc.kml 应含来源标注")
	}
	// 解析兼容：description 不影响读回
	back, err := Parse([]byte(kml), "x.kml")
	if err != nil || len(back.Features) != 1 {
		t.Errorf("含 description 的 KML 应正常解析: %v", err)
	}
}

func TestKMLStyleColor(t *testing.T) {
	if got := kmlStyleColor("#1e88e5", 0.75); got != "bfe5881e" {
		t.Errorf("颜色转换错误: %s", got)
	}
	if got := kmlStyleColor("#abc", 1); got != "ffccbbaa" {
		t.Errorf("短十六进制颜色转换错误: %s", got)
	}
}

func TestWriteKMLStyles(t *testing.T) {
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		feature(geom("LineString", [][]float64{{113, 23}, {114, 24}}), map[string]any{
			"name": "彩色线路", "_kmlLineColor": "#1e88e5", "_kmlLineWidth": 4.5, "_kmlLineOpacity": 0.75,
		}),
		feature(geom("Point", []float64{113.1, 23.1}), map[string]any{
			"name": "普通点", "_kmlLabelColor": "#123456", "_kmlIconColor": "#abcdef",
		}),
		feature(geom("Point", []float64{113.2, 23.2}), map[string]any{
			"name": "照片点", "photo": "/tmp/a.jpg", "_kmlLabelColor": "#123456", "_kmlIconColor": "#abcdef",
		}),
	}}
	out := string(WriteKML(fc))
	if !strings.Contains(out, "<LineStyle><color>bfe5881e</color><width>4.5</width></LineStyle>") {
		t.Errorf("KML 未写入线路颜色/宽度: %s", out)
	}
	if !strings.Contains(out, "<LabelStyle><color>ff563412</color></LabelStyle>") {
		t.Errorf("KML 未写入点位文字颜色: %s", out)
	}
	if !strings.Contains(out, "<IconStyle><color>ffefcdab</color></IconStyle>") {
		t.Errorf("KML 未写入普通点位图标颜色: %s", out)
	}

	photoFC := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		feature(geom("Point", []float64{113.2, 23.2}), map[string]any{
			"name": "照片点", "photo": "/tmp/a.jpg", "_kmlLabelColor": "#123456", "_kmlIconColor": "#abcdef",
		}),
	}}
	photoDoc := string(WriteKMZDoc(photoFC, map[string]string{"/tmp/a.jpg": "files/a.jpg"}))
	if !strings.Contains(photoDoc, "<IconStyle><Icon><href>files/a.jpg</href></Icon></IconStyle>") {
		t.Errorf("KMZ 照片样式丢失: %s", photoDoc)
	}
	if strings.Contains(photoDoc, "<IconStyle><color>") {
		t.Errorf("照片不应叠加点位颜色: %s", photoDoc)
	}
}

func TestWriteKMLPreservesRemotePhotoURL(t *testing.T) {
	const remoteURL = "https://example.com/photo.jpg?x=1&y=2"
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		feature(geom("Point", []float64{113.1, 23.1}), map[string]any{
			"name": "缓存照片", "photo": "/tmp/cache.jpg", "photoUrl": remoteURL,
		}),
		feature(geom("Point", []float64{113.2, 23.2}), map[string]any{
			"name": "直接远程照片", "photo": remoteURL,
		}),
		feature(geom("Point", []float64{113.3, 23.3}), map[string]any{
			"name": "本地照片", "photo": "/tmp/local.jpg",
		}),
	}}
	out := string(WriteKML(fc))
	if got := strings.Count(out, "<href>"+xmlEscape(remoteURL)+"</href>"); got != 2 {
		t.Fatalf("KML 应保留两个远程照片 URL，实际 %d 个：%s", got, out)
	}
	if strings.Contains(out, "/tmp/cache.jpg") || strings.Contains(out, "/tmp/local.jpg") {
		t.Fatalf("KML 不应写入本地缓存或本地照片路径：%s", out)
	}
	back, err := Parse([]byte(out), "remote.kml")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range back.Features {
		name, _ := f.Properties["name"].(string)
		photo, hasPhoto := f.Properties["photo"].(string)
		switch name {
		case "缓存照片", "直接远程照片":
			if !hasPhoto || photo != remoteURL {
				t.Errorf("%s 回读后远程 URL = %q，期望 %q", name, photo, remoteURL)
			}
		case "本地照片":
			if hasPhoto {
				t.Errorf("本地照片路径不应写入单个 KML：%q", photo)
			}
		}
	}
}

func TestKMLStyleFrontendWiring(t *testing.T) {
	js, err := os.ReadFile("../../frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{
		"function withKmlExportStyle(f, e)",
		"_kmlLineColor", "_kmlLineWidth", "_kmlLineOpacity", "_kmlLabelColor",
		"e.style && e.style.iconDefaultColor ? pointTypeColor(ptype) : labelColor",
	} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("KML 样式前端接线缺少 %q", frag)
		}
	}
}
