package track

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

// Write 把 FeatureCollection 序列化为 KML 或 GPX。
func Write(fc *FeatureCollection, format string) ([]byte, error) {
	switch strings.ToLower(format) {
	case "kml":
		return WriteKML(fc), nil
	case "gpx":
		return WriteGPX(fc), nil
	}
	return nil, fmt.Errorf("不支持的导出格式: %s", format)
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// AppVersion 应用版本号（main 包 NewApp 时写入 Version 常量），用于导出文件来源标注。
var AppVersion = ""

// exportSource 导出文件来源标注（如 "TrailMap x.y.z"）。
func exportSource() string {
	if AppVersion == "" {
		return "TrailMap"
	}
	return "TrailMap " + AppVersion
}

func coordStr(c []float64) string {
	parts := []string{
		strconv.FormatFloat(c[0], 'f', -1, 64),
		strconv.FormatFloat(c[1], 'f', -1, 64),
	}
	if len(c) >= 3 {
		parts = append(parts, strconv.FormatFloat(c[2], 'f', -1, 64))
	}
	return strings.Join(parts, ",")
}

func coordsStr(coords [][]float64) string {
	parts := make([]string, len(coords))
	for i, c := range coords {
		parts[i] = coordStr(c)
	}
	return strings.Join(parts, " ")
}

func featureName(f Feature) string {
	if n, ok := f.Properties["name"].(string); ok {
		return n
	}
	return ""
}

// featureType 点位类型（properties.type，GPX <type> / KML ExtendedData）。
func featureType(f Feature) string {
	if v, ok := f.Properties["type"].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// featureTracks 点位归属轨迹（properties.tracks 字符串数组；空=共享）。
func featureTracks(f Feature) []string {
	raw, ok := f.Properties["tracks"]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		var out []string
		for _, x := range v {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// geomList 展开 Multi* 为单几何列表（写 KML/GPX 时逐条输出）。
func geomList(f Feature) []map[string]any {
	g := f.Geometry
	switch g["type"] {
	case "MultiPoint":
		var out []map[string]any
		for _, c := range g["coordinates"].([]any) {
			out = append(out, map[string]any{"type": "Point", "coordinates": c})
		}
		return out
	case "MultiLineString":
		var out []map[string]any
		for _, c := range g["coordinates"].([]any) {
			out = append(out, map[string]any{"type": "LineString", "coordinates": c})
		}
		return out
	case "MultiPolygon":
		var out []map[string]any
		for _, c := range g["coordinates"].([]any) {
			out = append(out, map[string]any{"type": "Polygon", "coordinates": c})
		}
		return out
	}
	return []map[string]any{g}
}

func kmlStyleColor(raw string, opacity float64) string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
	if s == "" {
		return ""
	}
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil || len(s) != 6 {
		v = 0xff5722
	}
	if opacity <= 0 || opacity > 1 {
		opacity = 1
	}
	alpha := uint64(opacity*255 + 0.5)
	return fmt.Sprintf("%02x%02x%02x%02x", alpha, v&0xff, (v>>8)&0xff, (v>>16)&0xff)
}

func kmlStyleNumber(props map[string]any, key string, fallback float64) float64 {
	if v, ok := props[key].(float64); ok {
		return v
	}
	return fallback
}

func isHTTPURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func kmlStyleForFeature(f Feature, hrefs map[string]string) string {
	t, _ := f.Geometry["type"].(string)
	props := f.Properties
	if t == "LineString" {
		raw, _ := props["_kmlLineColor"].(string)
		if raw == "" {
			return ""
		}
		width := kmlStyleNumber(props, "_kmlLineWidth", 3)
		return "<Style><LineStyle><color>" + kmlStyleColor(raw, kmlStyleNumber(props, "_kmlLineOpacity", 1)) +
			"</color><width>" + strconv.FormatFloat(width, 'f', -1, 64) + "</width></LineStyle></Style>\n"
	}
	if t != "Point" {
		return ""
	}
	var b strings.Builder
	labelRaw, _ := props["_kmlLabelColor"].(string)
	iconRaw, _ := props["_kmlIconColor"].(string)
	photo, _ := props["photo"].(string)
	href := ""
	if hrefs != nil && photo != "" {
		href = hrefs[photo]
	} else if hrefs == nil {
		remote, _ := props["photoUrl"].(string)
		if !isHTTPURL(remote) {
			remote = photo
		}
		if isHTTPURL(remote) {
			href = remote
		}
	}
	if labelRaw == "" && iconRaw == "" && href == "" {
		return ""
	}
	b.WriteString("<Style>")
	if labelRaw != "" {
		b.WriteString("<LabelStyle><color>" + kmlStyleColor(labelRaw, 1) + "</color></LabelStyle>")
	}
	if href != "" {
		b.WriteString("<IconStyle><Icon><href>" + xmlEscape(href) + "</href></Icon></IconStyle>")
	} else if photo == "" && iconRaw != "" {
		b.WriteString("<IconStyle><color>" + kmlStyleColor(iconRaw, 1) + "</color></IconStyle>")
	}
	b.WriteString("</Style>\n")
	return b.String()
}

// WriteKML 输出 KML 2.2。
func WriteKML(fc *FeatureCollection) []byte {
	return writeKML(fc, nil)
}

// WriteKMZDoc 输出 KMZ 内 doc.kml：带 photo 属性且在 hrefs（绝对路径 → zip 内
// 引用路径）中的 Point 追加 <Style><IconStyle><Icon><href> 引用（Google Earth 兼容）。
func WriteKMZDoc(fc *FeatureCollection, hrefs map[string]string) []byte {
	return writeKML(fc, hrefs)
}

func writeKML(fc *FeatureCollection, hrefs map[string]string) []byte {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<kml xmlns=\"http://www.opengis.net/kml/2.2\">\n<Document>\n")
	// 来源标注（v1.14.1）：KMZ 的 doc.kml 走同一 writer 自然覆盖
	b.WriteString("<description>本文件由 " + xmlEscape(exportSource()) + " 导出</description>\n")
	// 归属分组（v1.14.0）：文件内有带 tracks 的点位时启用 Folder 结构——
	// 单归属点位与对应轨迹的 LineString 同 Folder（Google Earth 可读）；
	// 多归属点位放顶层；ExtendedData 对所有归属点位都写（自家解析以它为准）。
	hasAttr := false
	for _, f := range fc.Features {
		if len(featureTracks(f)) > 0 {
			hasAttr = true
			break
		}
	}
	type kmlItem struct {
		f Feature
		g map[string]any
	}
	writeItem := func(it kmlItem) {
		name := xmlEscape(featureName(it.f))
		tracks := featureTracks(it.f)
		b.WriteString("<Placemark>\n<name>" + name + "</name>\n")
		if it.g["type"] == "Point" {
			ptype := featureType(it.f)
			if len(tracks) > 0 || ptype != "" {
				b.WriteString("<ExtendedData>")
				if len(tracks) > 0 {
					b.WriteString("<Data name=\"track\"><value>" +
						xmlEscape(strings.Join(tracks, ",")) + "</value></Data>")
				}
				if ptype != "" {
					b.WriteString("<Data name=\"type\"><value>" + xmlEscape(ptype) + "</value></Data>")
				}
				b.WriteString("</ExtendedData>\n")
			}
		}
		switch it.g["type"] {
		case "Point":
			b.WriteString(kmlStyleForFeature(it.f, hrefs))
			b.WriteString("<Point><coordinates>" + coordStr(toFloats(it.g["coordinates"])) + "</coordinates></Point>\n")
		case "LineString":
			b.WriteString(kmlStyleForFeature(it.f, nil))
			b.WriteString("<LineString><coordinates>" + coordsStr(toFloatsList(it.g["coordinates"])) + "</coordinates></LineString>\n")
		case "Polygon":
			rings := toRings(it.g["coordinates"])
			if len(rings) > 0 {
				b.WriteString("<Polygon><outerBoundaryIs><LinearRing><coordinates>" +
					coordsStr(rings[0]) + "</coordinates></LinearRing></outerBoundaryIs>")
				for _, ring := range rings[1:] {
					b.WriteString("<innerBoundaryIs><LinearRing><coordinates>" +
						coordsStr(ring) + "</coordinates></LinearRing></innerBoundaryIs>")
				}
				b.WriteString("</Polygon>\n")
			}
		}
		b.WriteString("</Placemark>\n")
	}
	if !hasAttr {
		for _, f := range fc.Features {
			for _, g := range geomList(f) {
				writeItem(kmlItem{f, g})
			}
		}
	} else {
		folderOrder := []string{}
		folders := map[string][]kmlItem{}
		var top []kmlItem
		addFolder := func(name string, it kmlItem) {
			if _, ok := folders[name]; !ok {
				folderOrder = append(folderOrder, name)
			}
			folders[name] = append(folders[name], it)
		}
		for _, f := range fc.Features {
			tracks := featureTracks(f)
			name := strings.TrimSpace(featureName(f))
			for _, g := range geomList(f) {
				t, _ := g["type"].(string)
				switch {
				case t == "Point" && len(tracks) == 1:
					addFolder(tracks[0], kmlItem{f, g}) // 单归属 → 轨迹 Folder
				case t == "Point":
					top = append(top, kmlItem{f, g}) // 多归属/共享 → 顶层
				case t == "LineString" && name != "":
					addFolder(name, kmlItem{f, g}) // 轨迹线进同名 Folder
				default:
					top = append(top, kmlItem{f, g})
				}
			}
		}
		for _, fn := range folderOrder {
			b.WriteString("<Folder>\n<name>" + xmlEscape(fn) + "</name>\n")
			for _, it := range folders[fn] {
				writeItem(it)
			}
			b.WriteString("</Folder>\n")
		}
		for _, it := range top {
			writeItem(it)
		}
	}
	b.WriteString("</Document>\n</kml>\n")
	return []byte(b.String())
}

// WriteGPX 输出 GPX 1.1。
func WriteGPX(fc *FeatureCollection) []byte {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	// 来源标注：creator 属性已写 "TrailMap x.y.z"，不再重复输出
	// <metadata><desc> 说明（v1.20.0 起）
	b.WriteString("<gpx version=\"1.1\" creator=\"" + xmlEscape(exportSource()) + "\" xmlns=\"http://www.topografix.com/GPX/1/1\" xmlns:trail=\"" + GPXTrailNS + "\">\n")

	wpt := func(c []float64, name string, tracks []string, ptype string) {
		b.WriteString(fmt.Sprintf("<wpt lat=\"%s\" lon=\"%s\">\n",
			strconv.FormatFloat(c[1], 'f', -1, 64), strconv.FormatFloat(c[0], 'f', -1, 64)))
		if len(c) >= 3 {
			b.WriteString("<ele>" + strconv.FormatFloat(c[2], 'f', -1, 64) + "</ele>\n")
		}
		b.WriteString("<name>" + xmlEscape(name) + "</name>\n")
		// 点位类型（v0.25.0）：GPX 1.1 规定的 <type>，语义回到「要素类型」
		//（如 start/finish/cp/aid/guide…），必须在 <extensions> 之前
		if ptype != "" {
			b.WriteString("<type>" + xmlEscape(ptype) + "</type>\n")
		}
		// 点位归属轨迹（v0.24.0）：写入 extensions/trail:trackRef（GPX 1.1 规范做法），
		// 多归属写多个 trackRef，共享点位不写。不再用 <type>——
		// <type> 留给点位属性（如 checkpoint/supportpoint）。
		if len(tracks) > 0 {
			b.WriteString("<extensions>\n")
			for _, tr := range tracks {
				b.WriteString("<trail:trackRef>" + xmlEscape(tr) + "</trail:trackRef>\n")
			}
			b.WriteString("</extensions>\n")
		}
		b.WriteString("</wpt>\n")
	}
	trkpt := func(c []float64) string {
		s := fmt.Sprintf("<trkpt lat=\"%s\" lon=\"%s\">",
			strconv.FormatFloat(c[1], 'f', -1, 64), strconv.FormatFloat(c[0], 'f', -1, 64))
		if len(c) >= 3 {
			s += "<ele>" + strconv.FormatFloat(c[2], 'f', -1, 64) + "</ele>"
		}
		return s + "</trkpt>\n"
	}

	for _, f := range fc.Features {
		name := featureName(f)
		for _, g := range geomList(f) {
			switch g["type"] {
			case "Point":
				wpt(toFloats(g["coordinates"]), name, featureTracks(f), featureType(f))
			case "LineString":
				b.WriteString("<trk>\n<name>" + xmlEscape(name) + "</name>\n<trkseg>\n")
				for _, c := range toFloatsList(g["coordinates"]) {
					b.WriteString(trkpt(c))
				}
				b.WriteString("</trkseg>\n</trk>\n")
			case "Polygon":
				// GPX 无面要素，外环导出为一条轨迹
				rings := toRings(g["coordinates"])
				if len(rings) > 0 {
					b.WriteString("<trk>\n<name>" + xmlEscape(name) + "</name>\n<trkseg>\n")
					for _, c := range rings[0] {
						b.WriteString(trkpt(c))
					}
					b.WriteString("</trkseg>\n</trk>\n")
				}
			}
		}
	}
	b.WriteString("</gpx>\n")
	return []byte(b.String())
}

// ---- GeoJSON 坐标解包辅助（feature 的 coordinates 是 any） ----

func toFloats(v any) []float64 {
	switch c := v.(type) {
	case []float64:
		return c
	case []any:
		out := make([]float64, len(c))
		for i, x := range c {
			out[i], _ = x.(float64)
		}
		return out
	}
	return nil
}

func toFloatsList(v any) [][]float64 {
	switch c := v.(type) {
	case [][]float64:
		return c
	case []any:
		out := make([][]float64, len(c))
		for i, x := range c {
			out[i] = toFloats(x)
		}
		return out
	}
	return nil
}

func toRings(v any) [][][]float64 {
	switch c := v.(type) {
	case []any:
		out := make([][][]float64, len(c))
		for i, x := range c {
			out[i] = toFloatsList(x)
		}
		return out
	}
	return nil
}
