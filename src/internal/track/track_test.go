package track

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSampleKML(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "救援队点位.kml"))
	if err != nil {
		t.Skipf("示例 KML 不存在: %v", err)
	}
	fc, err := Parse(data, "救援队点位.kml")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	var points, lines int
	for _, f := range fc.Features {
		switch f.Geometry["type"] {
		case "Point":
			points++
			if _, ok := f.Properties["name"]; !ok {
				t.Errorf("Point 缺少 name 属性")
			}
			if f.Properties["source"] != "kml" {
				t.Errorf("source 应为 kml, 得到 %v", f.Properties["source"])
			}
			coords, ok := f.Geometry["coordinates"].([]float64)
			if !ok || len(coords) < 2 {
				t.Errorf("Point 坐标格式错误: %v", f.Geometry["coordinates"])
			}
		case "LineString":
			lines++
			coords, ok := f.Geometry["coordinates"].([][]float64)
			if !ok || len(coords) < 2 {
				t.Errorf("LineString 坐标格式错误")
			}
		default:
			t.Errorf("意外的几何类型: %v", f.Geometry["type"])
		}
	}
	if points != 25 || lines != 1 {
		t.Fatalf("期望 25 点 + 1 线, 得到 %d 点 + %d 线", points, lines)
	}
}

func TestParseKMLBOM(t *testing.T) {
	kml := []byte("\xef\xbb\xbf<?xml version=\"1.0\"?><kml xmlns=\"http://www.opengis.net/kml/2.2\"><Document><Placemark><name>测试点</name><Point><coordinates>113.0,23.0,10.5</coordinates></Point></Placemark></Document></kml>")
	fc, err := Parse(kml, "t.kml")
	if err != nil {
		t.Fatal(err)
	}
	if len(fc.Features) != 1 {
		t.Fatalf("期望 1 个要素, 得到 %d", len(fc.Features))
	}
	if fc.Features[0].Properties["name"] != "测试点" {
		t.Errorf("name 错误: %v", fc.Features[0].Properties["name"])
	}
	coords := fc.Features[0].Geometry["coordinates"].([]float64)
	if len(coords) != 3 || coords[0] != 113.0 || coords[1] != 23.0 || coords[2] != 10.5 {
		t.Errorf("坐标错误: %v", coords)
	}
}

func TestParseKMLNamespaceAndMulti(t *testing.T) {
	kml := []byte(`<?xml version="1.0"?><kml xmlns="http://www.opengis.net/kml/2.2"><Document>
<Placemark><name>折线</name><LineString><coordinates>113,23 114,24 115,25</coordinates></LineString></Placemark>
<Placemark><name>多几何</name><MultiGeometry><Point><coordinates>113,23</coordinates></Point><Point><coordinates>114,24</coordinates></Point></MultiGeometry></Placemark>
<Placemark><name>面</name><Polygon><outerBoundaryIs><LinearRing><coordinates>113,23 114,23 114,24 113,23</coordinates></LinearRing></outerBoundaryIs></Polygon></Placemark>
</Document></kml>`)
	fc, err := Parse(kml, "t.kml")
	if err != nil {
		t.Fatal(err)
	}
	if len(fc.Features) != 3 {
		t.Fatalf("期望 3 个要素, 得到 %d", len(fc.Features))
	}
	types := []string{"LineString", "MultiPoint", "Polygon"}
	for i, want := range types {
		if fc.Features[i].Geometry["type"] != want {
			t.Errorf("要素 %d 类型: 期望 %s, 得到 %v", i, want, fc.Features[i].Geometry["type"])
		}
	}
}

func TestParseGxTrack(t *testing.T) {
	kml := []byte(`<kml xmlns="http://www.opengis.net/kml/2.2" xmlns:gx="http://www.google.com/kml/ext/2.2"><Document>
<Placemark><name>gx轨迹</name><gx:Track><gx:coord>113.1 23.1 100</gx:coord><gx:coord>113.2 23.2 110</gx:coord><gx:coord>113.3 23.3 120</gx:coord></gx:Track></Placemark>
</Document></kml>`)
	fc, err := Parse(kml, "t.kml")
	if err != nil {
		t.Fatal(err)
	}
	if len(fc.Features) != 1 || fc.Features[0].Geometry["type"] != "LineString" {
		t.Fatalf("gx:Track 解析错误: %+v", fc.Features)
	}
	coords := fc.Features[0].Geometry["coordinates"].([][]float64)
	if len(coords) != 3 || coords[0][2] != 100 {
		t.Errorf("gx:coord 坐标错误: %v", coords)
	}
}

func TestParseGPX(t *testing.T) {
	gpx := []byte(`<?xml version="1.0"?>
<gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1">
  <wpt lat="23.1" lon="113.1"><name>营地</name><ele>520.5</ele></wpt>
  <wpt lat="23.2" lon="113.2"><name>水源</name></wpt>
  <rte><name>路线A</name><rtept lat="23.0" lon="113.0"/><rtept lat="23.1" lon="113.1"/><rtept lat="23.2" lon="113.2"/></rte>
  <trk><name>轨迹B</name>
    <trkseg><trkpt lat="23.0" lon="113.0"><ele>100</ele></trkpt><trkpt lat="23.05" lon="113.05"><ele>150</ele></trkpt></trkseg>
    <trkseg><trkpt lat="23.05" lon="113.05"/><trkpt lat="23.1" lon="113.1"/></trkseg>
  </trk>
</gpx>`)
	fc, err := Parse(gpx, "t.gpx")
	if err != nil {
		t.Fatal(err)
	}
	var pts, lines, multi int
	for _, f := range fc.Features {
		switch f.Geometry["type"] {
		case "Point":
			pts++
		case "LineString":
			lines++
		case "MultiLineString":
			multi++
		}
		if f.Properties["source"] != "gpx" {
			t.Errorf("source 应为 gpx")
		}
	}
	if pts != 2 {
		t.Errorf("期望 2 个 wpt, 得到 %d", pts)
	}
	// 新口径：1 rte（LineString）+ 1 个 trk（两 seg → MultiLineString）
	if lines != 1 || multi != 1 {
		t.Errorf("期望 1 LineString + 1 MultiLineString, 得到 %d/%d", lines, multi)
	}
	// 第一个 wpt 带 ele → 三维坐标
	c := fc.Features[0].Geometry["coordinates"].([]float64)
	if len(c) != 3 || c[2] != 520.5 {
		t.Errorf("wpt 高程错误: %v", c)
	}
	if fc.Features[0].Properties["name"] != "营地" {
		t.Errorf("wpt name 错误: %v", fc.Features[0].Properties["name"])
	}
	// MultiLineString 保留断点：2 段、各 2 点、第二段无 ele（二维坐标）
	var ml Feature
	for _, f := range fc.Features {
		if f.Geometry["type"] == "MultiLineString" {
			ml = f
		}
	}
	segs := ml.Geometry["coordinates"].([]any)
	if len(segs) != 2 {
		t.Fatalf("MultiLineString 应有 2 段, 得到 %d", len(segs))
	}
	seg1 := segs[0].([][]float64)
	if len(seg1) != 2 || len(seg1[0]) != 3 || seg1[1][2] != 150 {
		t.Errorf("seg1 点/高程错误: %v", seg1)
	}
	seg2 := segs[1].([][]float64)
	if len(seg2) != 2 || len(seg2[0]) != 2 {
		t.Errorf("seg2 应为 2 个二维点: %v", seg2)
	}
	if ml.Properties["name"] != "轨迹B" {
		t.Errorf("trk name 错误: %v", ml.Properties["name"])
	}
}

// 单 trk 单 seg → LineString；多 trk 各一个 feature；少于 2 点 seg 忽略
func TestParseGPXTrkBoundary(t *testing.T) {
	gpx := []byte(`<?xml version="1.0"?>
<gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1">
  <trk><name>单seg轨迹</name><trkseg><trkpt lat="23.0" lon="113.0"/><trkpt lat="23.1" lon="113.1"/></trkseg></trk>
  <trk><name>多seg轨迹</name>
    <trkseg><trkpt lat="23.0" lon="113.0"><ele>10</ele></trkpt><trkpt lat="23.05" lon="113.05"><ele>20</ele></trkpt></trkseg>
    <trkseg><trkpt lat="23.2" lon="113.2"/></trkseg>
    <trkseg><trkpt lat="23.3" lon="113.3"><ele>30</ele></trkpt><trkpt lat="23.35" lon="113.35"><ele>35</ele></trkpt><trkpt lat="23.4" lon="113.4"><ele>40</ele></trkpt></trkseg>
  </trk>
</gpx>`)
	fc, err := Parse(gpx, "t.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if len(fc.Features) != 2 {
		t.Fatalf("两个 trk 应各一个 feature, 得到 %d", len(fc.Features))
	}
	if fc.Features[0].Geometry["type"] != "LineString" {
		t.Errorf("单 seg 应为 LineString: %v", fc.Features[0].Geometry["type"])
	}
	g := fc.Features[1].Geometry
	if g["type"] != "MultiLineString" {
		t.Fatalf("多 seg 应为 MultiLineString: %v", g["type"])
	}
	segs := g["coordinates"].([]any)
	if len(segs) != 2 { // 单点 seg 被忽略
		t.Fatalf("有效 seg 应为 2, 得到 %d", len(segs))
	}
	// 断点保留：seg1 2 点、seg2 3 点，首尾不强行连接
	s1 := segs[0].([][]float64)
	s2 := segs[1].([][]float64)
	if len(s1) != 2 || len(s2) != 3 {
		t.Errorf("seg 点数错误: %d/%d", len(s1), len(s2))
	}
	if s1[1][1] == s2[0][1] && s1[1][0] == s2[0][0] {
		t.Error("不应强行连接 seg 首尾")
	}
	// 高程保持
	if s1[0][2] != 10 || s2[2][2] != 40 {
		t.Errorf("高程未保持: %v / %v", s1[0], s2[2])
	}
}

func TestParseUnknownFormat(t *testing.T) {
	if _, err := Parse([]byte("<html></html>"), "x.txt"); err == nil {
		t.Fatal("未知格式应返回错误")
	}
}
