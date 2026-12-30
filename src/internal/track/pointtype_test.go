package track

import (
	"strings"
	"testing"
)

func typeOf(t *testing.T, fc *FeatureCollection, name string) string {
	t.Helper()
	for _, f := range fc.Features {
		if featureName(f) == name {
			v, _ := f.Properties["type"].(string)
			return v
		}
	}
	t.Fatalf("要素 %q 不存在", name)
	return ""
}

func typedPtFeat(name, ptype string, tracks ...string) Feature {
	f := ptFeat(name, tracks...)
	f.Properties["type"] = ptype
	return f
}

// 点位类型（v0.25.0）：<type> 表示点位属性，写 <extensions> 之前，读回不变；
// 归属仍走 trail:trackRef，两者互不干扰。
func TestGPXPointTypeRoundTrip(t *testing.T) {
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		lineFeat("15K", [][]float64{{113.0, 23.0}, {113.1, 23.1}}),
		typedPtFeat("CP1", "aid", "15K"),
		typedPtFeat("CP2", "checkpoint"),
	}}
	out := string(WriteGPX(fc))
	seg := wptSegment(t, out, "CP1")
	ti := strings.Index(seg, "<type>aid</type>")
	ei := strings.Index(seg, "<extensions>")
	if ti < 0 || ei < 0 || ti > ei {
		t.Fatalf("<type> 应在 <extensions> 之前且值为 aid:\n%s", seg)
	}
	if !strings.Contains(seg, "<trail:trackRef>15K</trail:trackRef>") {
		t.Errorf("CP1 归属应保留:\n%s", seg)
	}
	back, err := Parse([]byte(out), "x.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if got := typeOf(t, back, "CP1"); got != "aid" {
		t.Errorf("CP1 type 还原错误: %q", got)
	}
	if got := tracksOf(t, back, "CP1"); len(got) != 1 || got[0] != "15K" {
		t.Errorf("CP1 归属还原错误: %v", got)
	}
	if got := typeOf(t, back, "CP2"); got != "checkpoint" {
		t.Errorf("CP2 type 还原错误: %q", got)
	}
	if got := tracksOf(t, back, "CP2"); len(got) != 0 {
		t.Errorf("CP2 应共享（无 tracks）: %v", got)
	}
}

// 旧文件兼容：<type> 当归属列表且能匹配本文件轨迹名 → 归属性，不当点位类型。
func TestGPXLegacyTypeStillAttribution(t *testing.T) {
	legacy := `<?xml version="1.0"?><gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1">` +
		`<wpt lat="23.1" lon="113.1"><name>X</name><type>15K,30K</type></wpt>` +
		`<wpt lat="23.2" lon="113.2"><name>Y</name><type>15K</type></wpt>` +
		`<trk><name>15K</name><trkseg><trkpt lat="23.0" lon="113.0"/><trkpt lat="23.1" lon="113.1"/></trkseg></trk>` +
		`<trk><name>30K</name><trkseg><trkpt lat="23.2" lon="113.2"/><trkpt lat="23.3" lon="113.3"/></trkseg></trk></gpx>`
	fc, err := Parse([]byte(legacy), "legacy.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if got := tracksOf(t, fc, "X"); len(got) != 2 {
		t.Errorf("旧格式 X 应还原双归属: %v", got)
	}
	if got := typeOf(t, fc, "X"); got != "" {
		t.Errorf("归属列表不应变成点位类型: %q", got)
	}
	if got := tracksOf(t, fc, "Y"); len(got) != 1 || got[0] != "15K" {
		t.Errorf("旧格式 Y 归属错误: %v", got)
	}
}

// 旧文件兼容：<type> 写的是已知点位类型且不匹配任何轨迹名 → 当作点位类型。
func TestGPXLegacyTypePointType(t *testing.T) {
	legacy := `<?xml version="1.0"?><gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1">` +
		`<wpt lat="23.1" lon="113.1"><name>水站</name><type>water</type></wpt>` +
		`<wpt lat="23.2" lon="113.2"><name>怪值</name><type>别的东西</type></wpt>` +
		`<trk><name>15K</name><trkseg><trkpt lat="23.0" lon="113.0"/><trkpt lat="23.1" lon="113.1"/></trkseg></trk></gpx>`
	fc, err := Parse([]byte(legacy), "legacy2.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if got := typeOf(t, fc, "水站"); got != "water" {
		t.Errorf("已知 type 应作为点位类型: %q", got)
	}
	if got := typeOf(t, fc, "怪值"); got != "" {
		t.Errorf("未知 type 不应作为点位类型: %q", got)
	}
}

// KML：点位类型写 ExtendedData Data[name=type]，读回一致。
func TestKMLPointTypeRoundTrip(t *testing.T) {
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		lineFeat("15K", [][]float64{{113.0, 23.0}, {113.1, 23.1}}),
		typedPtFeat("CP1", "rescue", "15K"),
	}}
	out := string(WriteKML(fc))
	if !strings.Contains(out, `<Data name="type"><value>rescue</value></Data>`) {
		t.Fatalf("KML 应写点位类型 ExtendedData:\n%s", out)
	}
	back, err := Parse([]byte(out), "x.kml")
	if err != nil {
		t.Fatal(err)
	}
	if got := typeOf(t, back, "CP1"); got != "rescue" {
		t.Errorf("KML type 还原错误: %q", got)
	}
	if got := tracksOf(t, back, "CP1"); len(got) != 1 || got[0] != "15K" {
		t.Errorf("KML 归属还原错误: %v", got)
	}
}
