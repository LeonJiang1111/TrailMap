package track

import (
	"strings"
	"testing"
)

func lineFeat(name string, coords [][]float64) Feature {
	return feature(geom("LineString", coords), map[string]any{"name": name})
}

func ptFeat(name string, tracks ...string) Feature {
	props := map[string]any{"name": name}
	if len(tracks) > 0 {
		props["tracks"] = tracks
	}
	return feature(geom("Point", []float64{113.1, 23.1}), props)
}

func tracksOf(t *testing.T, fc *FeatureCollection, name string) []string {
	t.Helper()
	for _, f := range fc.Features {
		if featureName(f) == name {
			raw, ok := f.Properties["tracks"]
			if !ok {
				return nil
			}
			out := []string{}
			switch v := raw.(type) {
			case []string:
				out = v
			case []any:
				for _, x := range v {
					out = append(out, x.(string))
				}
			}
			return out
		}
	}
	t.Fatalf("要素 %q 不存在", name)
	return nil
}

// GPX：归属写入 extensions/trail:trackRef（多归属多个元素、共享不写）；<type> 留给点位属性。
func TestGPXTracksRoundTrip(t *testing.T) {
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		lineFeat("15K", [][]float64{{113.0, 23.0}, {113.1, 23.1}}),
		lineFeat("30K", [][]float64{{113.2, 23.2}, {113.3, 23.3}}),
		ptFeat("P1", "15K"),
		ptFeat("P2", "15K", "30K"),
		ptFeat("P3"),
	}}
	out := string(WriteGPX(fc))
	// 根节点必须声明 trail 命名空间（extensions 里的前缀才有意义）
	if !strings.Contains(out, `xmlns:trail="`+GPXTrailNS+`"`) {
		t.Error("gpx 根节点应声明 xmlns:trail 命名空间")
	}
	if !strings.Contains(out, "<trail:trackRef>15K</trail:trackRef>") {
		t.Error("P1 应写 <trail:trackRef>15K</trail:trackRef>")
	}
	// P2 多归属 → 两个 trackRef
	p2 := wptSegment(t, out, "P2")
	if strings.Count(p2, "<trail:trackRef>") != 2 {
		t.Errorf("P2 应写两个 trail:trackRef:\n%s", p2)
	}
	if !strings.Contains(p2, "<trail:trackRef>30K</trail:trackRef>") {
		t.Errorf("P2 缺少 30K 归属:\n%s", p2)
	}
	// 归属不再写进 <type>
	if strings.Contains(out, "<type>") {
		t.Error("归属不应再写入 <type>（<type> 留给点位属性）")
	}
	// P3（共享）wpt 段内既无 extensions 也无 type
	p3 := wptSegment(t, out, "P3")
	if strings.Contains(p3, "<extensions>") || strings.Contains(p3, "<type>") {
		t.Errorf("共享点位 P3 不应写归属:\n%s", p3)
	}
	// 读回
	back, err := Parse([]byte(out), "x.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if got := tracksOf(t, back, "P1"); len(got) != 1 || got[0] != "15K" {
		t.Errorf("P1 归属还原错误: %v", got)
	}
	if got := tracksOf(t, back, "P2"); len(got) != 2 {
		t.Errorf("P2 多归属还原错误: %v", got)
	}
	if got := tracksOf(t, back, "P3"); len(got) != 0 {
		t.Errorf("P3 应为共享（无 tracks）: %v", got)
	}
	// 外来文件：type 值与本文件轨迹名不匹配 → 共享
	foreign := `<?xml version="1.0"?><gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1">` +
		`<wpt lat="23.1" lon="113.1"><name>X</name><type>别的东西</type></wpt>` +
		`<trk><name>15K</name><trkseg><trkpt lat="23.0" lon="113.0"/><trkpt lat="23.1" lon="113.1"/></trkseg></trk></gpx>`
	bf, err := Parse([]byte(foreign), "y.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if got := tracksOf(t, bf, "X"); len(got) != 0 {
		t.Errorf("外来不匹配 type 应过滤为共享: %v", got)
	}
}

// KML：单归属进 Folder（与轨迹同 Folder）、多归属顶层+ExtendedData、共享顶层无 ExtendedData；
// 解析还原（ExtendedData 优先）；Folder 回退解析；外来 Folder 名不匹配过滤。
func TestKMLTracksRoundTrip(t *testing.T) {
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		lineFeat("15K", [][]float64{{113.0, 23.0}, {113.1, 23.1}}),
		lineFeat("30K", [][]float64{{113.2, 23.2}, {113.3, 23.3}}),
		ptFeat("P1", "15K"),
		ptFeat("P2", "15K", "30K"),
		ptFeat("P3"),
	}}
	out := string(WriteKML(fc))
	// Folder 结构：15K Folder 同时含轨迹线与 P1
	fi := strings.Index(out, "<Folder>\n<name>15K</name>")
	if fi < 0 {
		t.Fatalf("应有 15K Folder:\n%s", out)
	}
	fe := strings.Index(out[fi:], "</Folder>")
	seg := out[fi : fi+fe]
	if !strings.Contains(seg, "<LineString>") || !strings.Contains(seg, "<name>P1</name>") {
		t.Errorf("15K Folder 应含轨迹线与 P1:\n%s", seg)
	}
	if !strings.Contains(seg, `Data name="track"`) {
		t.Error("Folder 内单归属点位也应写 ExtendedData")
	}
	// P2 顶层（不在任何 Folder 内）+ ExtendedData 双归属
	p2i := strings.Index(out, "<name>P2</name>")
	if !strings.Contains(out[p2i:], `<value>15K,30K</value>`) {
		t.Error("P2 应写多归属 ExtendedData")
	}
	p3i := strings.Index(out, "<name>P3</name>")
	segEnd := p3i + 200
	if segEnd > len(out) {
		segEnd = len(out)
	}
	if strings.Contains(out[p3i:segEnd], "ExtendedData") {
		t.Error("共享点位 P3 不应写 ExtendedData")
	}
	// 读回（ExtendedData 口径）
	back, err := Parse([]byte(out), "x.kml")
	if err != nil {
		t.Fatal(err)
	}
	if got := tracksOf(t, back, "P1"); len(got) != 1 || got[0] != "15K" {
		t.Errorf("P1 归属还原错误: %v", got)
	}
	if got := tracksOf(t, back, "P2"); len(got) != 2 {
		t.Errorf("P2 多归属还原错误: %v", got)
	}
	if got := tracksOf(t, back, "P3"); len(got) != 0 {
		t.Errorf("P3 应为共享: %v", got)
	}
}

// KML Folder 回退：无 ExtendedData 时按所在 Folder 名归属性（仅限匹配的轨迹名）。
func TestKMLFolderFallback(t *testing.T) {
	kml := `<?xml version="1.0"?><kml xmlns="http://www.opengis.net/kml/2.2"><Document>
<Folder><name>15K</name>
<Placemark><name>15K</name><LineString><coordinates>113.0,23.0 113.1,23.1</coordinates></LineString></Placemark>
<Placemark><name>CP1</name><Point><coordinates>113.05,23.05</coordinates></Point></Placemark>
</Folder>
<Folder><name>陌生组</name>
<Placemark><name>CP2</name><Point><coordinates>113.15,23.15</coordinates></Point></Placemark>
</Folder>
</Document></kml>`
	fc, err := Parse([]byte(kml), "f.kml")
	if err != nil {
		t.Fatal(err)
	}
	if got := tracksOf(t, fc, "CP1"); len(got) != 1 || got[0] != "15K" {
		t.Errorf("Folder 回退归属错误: %v", got)
	}
	if got := tracksOf(t, fc, "CP2"); len(got) != 0 {
		t.Errorf("不匹配轨迹名的 Folder 应过滤为共享: %v", got)
	}
}

// 无归属文件：KML 输出不产生 Folder/ExtendedData（向后兼容，输出与旧版一致）。
func TestKMLNoAttributionFlat(t *testing.T) {
	fc := &FeatureCollection{Type: "FeatureCollection", Features: []Feature{
		lineFeat("15K", [][]float64{{113.0, 23.0}, {113.1, 23.1}}),
		ptFeat("P1"),
	}}
	out := string(WriteKML(fc))
	if strings.Contains(out, "<Folder>") || strings.Contains(out, "ExtendedData") {
		t.Error("无归属文件不应产生 Folder/ExtendedData")
	}
}

// v1.16.0：两步路 description <img src> 提取（files/ 相对路径、远程 URL、无 img、CDATA 变体）
func TestExtractImgSrc(t *testing.T) {
	cases := []struct{ in, want string }{
		{`<div><img src="files/gerImage_abc.jpg"/></div>`, "files/gerImage_abc.jpg"},
		{`<div><img width="100" src="https://down-files.2bulu.com/f/dn1?downParams=xx"/></div>`, "https://down-files.2bulu.com/f/dn1?downParams=xx"},
		{`<img src='files/a.png'>`, "files/a.png"},
		{`<DIV><IMG SRC="files/up.JPG"></DIV>`, "files/up.JPG"},
		{`<img  src = "files/sp.jpg" />`, "files/sp.jpg"},
		{`纯文本无图`, ""},
		{``, ""},
		{`<img>`, ""},
	}
	for _, c := range cases {
		if got := extractImgSrc(c.in); got != c.want {
			t.Errorf("extractImgSrc(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// 两步路 KML：IconStyle 与 img 共存时 IconStyle 优先；仅 img 时 img 兜底；
// 「标注点」Folder 名不匹配轨迹名 → 点位不误归属（共享）。
func TestParseTwobuluKML(t *testing.T) {
	kml := `<?xml version="1.0"?><kml xmlns="http://www.opengis.net/kml/2.2"><Document>
<Placemark><name>20K</name><LineString><coordinates>113.0,23.0 113.1,23.1</coordinates></LineString></Placemark>
<Folder id="TbuluHisPointFolder"><name>标注点</name>
<Placemark><name>有style</name>
<Style><IconStyle><Icon><href>files/a.jpg</href></Icon></IconStyle></Style>
<description><![CDATA[<div><img src="files/b.jpg"/></div>]]></description>
<Point><coordinates>113.01,23.01</coordinates></Point></Placemark>
<Placemark><name>右转上台阶走土路</name>
<description><![CDATA[<div><img src="files/gerImage_x.jpg"/></div>]]></description>
<Point><coordinates>113.02,23.02</coordinates></Point></Placemark>
<Placemark><name>无照片</name><Point><coordinates>113.03,23.03</coordinates></Point></Placemark>
</Folder>
</Document></kml>`
	fc, err := Parse([]byte(kml), "x.kml")
	if err != nil {
		t.Fatal(err)
	}
	photos := map[string]string{}
	for _, f := range fc.Features {
		if f.Geometry["type"] == "Point" {
			p, _ := f.Properties["photo"].(string)
			photos[featureName(f)] = p
			if tr, ok := f.Properties["tracks"]; ok {
				t.Errorf("标注点 Folder 不应产生归属: %v", tr)
			}
		}
	}
	if photos["有style"] != "files/a.jpg" {
		t.Errorf("IconStyle 应优先于 img src: %q", photos["有style"])
	}
	if photos["右转上台阶走土路"] != "files/gerImage_x.jpg" {
		t.Errorf("img src 兜底提取失败: %q", photos["右转上台阶走土路"])
	}
	if photos["无照片"] != "" {
		t.Errorf("无照片点位不应带 photo: %q", photos["无照片"])
	}
}

// wptSegment 取指定名称 wpt 的整段 XML，便于断言单个点位写了什么。
func wptSegment(t *testing.T, out, name string) string {
	t.Helper()
	i := strings.Index(out, "<name>"+name+"</name>")
	if i < 0 {
		t.Fatalf("缺少点位 %s", name)
	}
	start := strings.LastIndex(out[:i], "<wpt")
	seg := out[start:]
	end := strings.Index(seg, "</wpt>")
	if end < 0 {
		t.Fatalf("点位 %s 的 wpt 未闭合", name)
	}
	return seg[:end]
}

// 旧文件兼容：历史上把 <type> 当归属列表（"15K,30K"），导入仍按归属还原；
// 名字匹配不上时按共享处理，<type> 本身不再被改写或误用。
func TestGPXLegacyTypeImport(t *testing.T) {
	legacy := `<?xml version="1.0"?><gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1">` +
		`<wpt lat="23.1" lon="113.1"><name>旧点位</name><type>15K,30K</type></wpt>` +
		`<wpt lat="23.2" lon="113.2"><name>检查点</name><type>checkpoint</type></wpt>` +
		`<trk><name>15K</name><trkseg><trkpt lat="23.0" lon="113.0"/><trkpt lat="23.1" lon="113.1"/></trkseg></trk>` +
		`<trk><name>30K</name><trkseg><trkpt lat="23.2" lon="113.2"/><trkpt lat="23.3" lon="113.3"/></trkseg></trk>` +
		`</gpx>`
	fc, err := Parse([]byte(legacy), "legacy.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if got := tracksOf(t, fc, "旧点位"); len(got) != 2 {
		t.Errorf("旧格式 <type> 归属应还原为 2 条: %v", got)
	}
	// <type>checkpoint</type> 不是任何轨迹名 → 共享（将来可作为点位属性使用）
	if got := tracksOf(t, fc, "检查点"); len(got) != 0 {
		t.Errorf("非轨迹名的 type 不应产生归属: %v", got)
	}
}

// 新格式导入：extensions 里带命名空间前缀/无前缀都能识别 trackRef。
func TestGPXTrackRefImportNamespaceless(t *testing.T) {
	plain := `<?xml version="1.0"?><gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1">` +
		`<wpt lat="23.1" lon="113.1"><name>P</name><extensions><trackRef>15K</trackRef></extensions></wpt>` +
		`<trk><name>15K</name><trkseg><trkpt lat="23.0" lon="113.0"/><trkpt lat="23.1" lon="113.1"/></trkseg></trk></gpx>`
	fc, err := Parse([]byte(plain), "plain.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if got := tracksOf(t, fc, "P"); len(got) != 1 || got[0] != "15K" {
		t.Errorf("无前缀 trackRef 应识别为 15K 归属: %v", got)
	}
}
