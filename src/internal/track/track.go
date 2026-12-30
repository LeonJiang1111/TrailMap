// Package track parses KML/GPX files into GeoJSON FeatureCollections.
package track

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

type Feature struct {
	Type       string         `json:"type"`
	Geometry   map[string]any `json:"geometry"`
	Properties map[string]any `json:"properties"`
}

type FeatureCollection struct {
	Type     string    `json:"type"`
	Features []Feature `json:"features"`
}

// Parse auto-detects KML or GPX and returns a GeoJSON FeatureCollection.
func Parse(data []byte, filename string) (*FeatureCollection, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	trimmed := bytes.TrimSpace(data)
	head := trimmed
	if len(head) > 4096 {
		head = head[:4096]
	}
	lower := bytes.ToLower(head)
	switch {
	case bytes.Contains(lower, []byte("<kml")):
		return parseKML(trimmed)
	case bytes.Contains(lower, []byte("<gpx")):
		return parseGPX(trimmed)
	}
	return nil, fmt.Errorf("无法识别的轨迹文件格式（非 KML/GPX）: %s", filename)
}

func geom(typ string, coords any) map[string]any {
	return map[string]any{"type": typ, "coordinates": coords}
}

func feature(g map[string]any, props map[string]any) Feature {
	if props == nil {
		props = map[string]any{}
	}
	return Feature{Type: "Feature", Geometry: g, Properties: props}
}

// parseCoordList parses KML "lon,lat[,alt] lon,lat[,alt] ..." into coordinate lists.
func parseCoordList(s string) [][]float64 {
	var out [][]float64
	for _, tok := range strings.Fields(s) {
		parts := strings.Split(tok, ",")
		if len(parts) < 2 {
			continue
		}
		lon, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		lat, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 != nil || err2 != nil {
			continue
		}
		pt := []float64{lon, lat}
		if len(parts) >= 3 {
			if alt, err := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64); err == nil {
				pt = append(pt, alt)
			}
		}
		out = append(out, pt)
	}
	return out
}

// ---------- KML ----------

func parseKML(data []byte) (*FeatureCollection, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	fc := &FeatureCollection{Type: "FeatureCollection"}

	var stack []string
	var folderStack []string // Folder 嵌套名（点位归属回退用）
	inPlacemark := false
	curName := ""
	curPhoto := ""     // IconStyle href（点位照片引用）
	curDesc := ""      // description（两步路照片 img src 提取源）
	curTrackAttr := "" // ExtendedData Data[name="track"] 归属轨迹（逗号分隔）
	curPointType := "" // ExtendedData Data[name="type"] 点位类型（v0.25.0）
	inDataTrack := false
	inDataType := false
	var geoms []map[string]any
	var gxPts [][]float64
	inGxTrack := false

	flush := func() {
		props := map[string]any{"name": strings.TrimSpace(curName), "source": "kml"}
		// 照片引用：IconStyle href 优先，description 内 <img src>（两步路格式）兜底
		if curPhoto == "" {
			curPhoto = extractImgSrc(curDesc)
		}
		if curPhoto != "" {
			props["photo"] = curPhoto
		}
		// 归属候选（_tracks 由 applyTrackAttribution 事后过滤为 properties.tracks）：
		// 优先 ExtendedData，缺失时回退 Folder 名
		if curPointType != "" {
			props["type"] = curPointType
		}
		if curTrackAttr != "" {
			props["_tracks"] = curTrackAttr
		} else {
			for i := len(folderStack) - 1; i >= 0; i-- {
				if folderStack[i] != "" {
					props["_tracks"] = folderStack[i]
					break
				}
			}
		}
		switch len(geoms) {
		case 0:
			return
		case 1:
			fc.Features = append(fc.Features, feature(geoms[0], props))
		default:
			kind := geoms[0]["type"].(string)
			same := true
			var coords []any
			for _, g := range geoms {
				if g["type"].(string) != kind {
					same = false
					break
				}
				coords = append(coords, g["coordinates"])
			}
			if same {
				multi := map[string]string{
					"Point": "MultiPoint", "LineString": "MultiLineString", "Polygon": "MultiPolygon",
				}[kind]
				fc.Features = append(fc.Features, feature(geom(multi, coords), props))
			} else {
				fc.Features = append(fc.Features, feature(
					map[string]any{"type": "GeometryCollection", "geometries": geoms}, props))
			}
		}
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "Placemark":
				inPlacemark = true
				curName = ""
				curPhoto = ""
				curDesc = ""
				curTrackAttr = ""
				curPointType = ""
				geoms = nil
				stack = append(stack, t.Name.Local)
				continue
			case "Folder":
				folderStack = append(folderStack, "")
				stack = append(stack, t.Name.Local)
				continue
			case "name":
				if inPlacemark && len(stack) > 0 && stack[len(stack)-1] == "Placemark" {
					var s string
					_ = dec.DecodeElement(&s, &t)
					curName = s
					continue
				}
				// Folder 名（点位归属回退）
				if !inPlacemark && len(stack) > 0 && stack[len(stack)-1] == "Folder" && len(folderStack) > 0 {
					var s string
					_ = dec.DecodeElement(&s, &t)
					folderStack[len(folderStack)-1] = strings.TrimSpace(s)
					continue
				}
			case "Data":
				// ExtendedData <Data name="track">（点位归属轨迹）/
				// <Data name="type">（点位类型，v0.25.0）
				if inPlacemark {
					for _, a := range t.Attr {
						if a.Name.Local != "name" {
							continue
						}
						switch a.Value {
						case "track":
							inDataTrack = true
						case "type":
							inDataType = true
						}
					}
				}
			case "value":
				if inDataTrack {
					var s string
					_ = dec.DecodeElement(&s, &t)
					curTrackAttr = strings.TrimSpace(s)
					continue
				}
				if inDataType {
					var s string
					_ = dec.DecodeElement(&s, &t)
					curPointType = strings.TrimSpace(s)
					continue
				}
			case "description":
				// 两步路照片引用在 description CDATA 的 <img src> 里
				if inPlacemark {
					var s string
					_ = dec.DecodeElement(&s, &t)
					curDesc = s
					continue
				}
			case "href":
				// <Style><IconStyle><Icon><href>…（KMZ 点位照片引用）
				if inPlacemark {
					var s string
					_ = dec.DecodeElement(&s, &t)
					curPhoto = strings.TrimSpace(s)
					continue
				}
			case "coordinates":
				if inPlacemark && len(stack) > 0 {
					parent := stack[len(stack)-1]
					var raw string
					_ = dec.DecodeElement(&raw, &t)
					pts := parseCoordList(raw)
					switch parent {
					case "Point":
						if len(pts) > 0 {
							geoms = append(geoms, geom("Point", pts[0]))
						}
					case "LineString":
						if len(pts) >= 2 {
							geoms = append(geoms, geom("LineString", pts))
						}
					case "LinearRing":
						if len(pts) >= 4 {
							geoms = append(geoms, geom("_ring", pts))
						}
					}
					continue
				}
			case "coord": // gx:coord "lon lat alt"
				if inGxTrack {
					var raw string
					_ = dec.DecodeElement(&raw, &t)
					f := strings.Fields(raw)
					if len(f) >= 2 {
						lon, e1 := strconv.ParseFloat(f[0], 64)
						lat, e2 := strconv.ParseFloat(f[1], 64)
						if e1 == nil && e2 == nil {
							pt := []float64{lon, lat}
							if len(f) >= 3 {
								if alt, e3 := strconv.ParseFloat(f[2], 64); e3 == nil {
									pt = append(pt, alt)
								}
							}
							gxPts = append(gxPts, pt)
						}
					}
					continue
				}
			case "Track":
				if inPlacemark {
					gxPts = nil
					inGxTrack = true
				}
			}
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			name := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			switch name {
			case "Folder":
				if len(folderStack) > 0 {
					folderStack = folderStack[:len(folderStack)-1]
				}
			case "Data":
				inDataTrack = false
				inDataType = false
			case "Track":
				if inGxTrack && len(gxPts) >= 2 {
					geoms = append(geoms, geom("LineString", gxPts))
				}
				inGxTrack = false
				gxPts = nil
			case "Polygon":
				var rings []any
				var rest []map[string]any
				for _, g := range geoms {
					if g["type"] == "_ring" {
						rings = append(rings, g["coordinates"])
					} else {
						rest = append(rest, g)
					}
				}
				if len(rings) > 0 {
					rest = append(rest, geom("Polygon", rings))
				}
				geoms = rest
			case "Placemark":
				flush()
				inPlacemark = false
			}
		}
	}
	if len(fc.Features) == 0 {
		return nil, fmt.Errorf("KML 中未解析到任何要素")
	}
	applyTrackAttribution(fc)
	return fc, nil
}

// extractImgSrc 从 KML description（常为 CDATA HTML）中提取第一个 <img src="...">
// 的 URL（两步路照片引用格式；支持单/双引号、大小写、src 前任意属性）。
func extractImgSrc(desc string) string {
	if desc == "" {
		return ""
	}
	lower := strings.ToLower(desc)
	i := strings.Index(lower, "<img")
	if i < 0 {
		return ""
	}
	rest := desc[i:]
	restLower := lower[i:]
	j := strings.Index(restLower, "src")
	if j < 0 {
		return ""
	}
	rest = rest[j+3:]
	rest = strings.TrimLeft(rest, " \t\r\n=")
	if len(rest) == 0 {
		return ""
	}
	quote := byte(0)
	if rest[0] == '"' || rest[0] == '\'' {
		quote = rest[0]
		rest = rest[1:]
	}
	if quote != 0 {
		if k := strings.IndexByte(rest, quote); k > 0 {
			return strings.TrimSpace(rest[:k])
		}
		return ""
	}
	// 无引号：到空白或 > 为止
	k := strings.IndexAny(rest, " \t\r\n>")
	if k <= 0 {
		return ""
	}
	return strings.TrimSpace(rest[:k])
}

// KnownPointTypes 点位类型（GPX <type>）的规范取值（v0.25.0，与 icons/SDF 文件名一致）。
// 仅用于兼容旧文件：旧格式把 <type> 当归属列表时，单个且不是已知类型的值不当点位类型。
var KnownPointTypes = map[string]bool{
	"start": true, "finish": true, "checkpoint": true, "timing": true, "aid": true,
	"water": true, "medical": true, "rescue": true, "guide": true, "marshal": true,
	"hazard": true, "alert": true, "cutoff": true, "exit": true, "parking": true,
	"transport": true, "camp": true, "dropbag": true, "viewpoint": true, "summit": true,
	"crossing": true, "toilet": true, "rest": true, "photo": true, "hotel": true,
}

// applyTrackAttribution 点位归属过滤（v1.14.0）：properties._tracks（解析期的候选归属，
// 逗号分隔字符串或字符串数组）只保留与文件内实际存在的轨迹名（LineString/MultiLineString
// 的 name）匹配的值，写入 properties.tracks；全不匹配视为共享（不写 tracks），
// 防止外来文件的垃圾值产生假归属。_tracks 临时键一律删除。
func applyTrackAttribution(fc *FeatureCollection) {
	names := map[string]bool{}
	for _, f := range fc.Features {
		t, _ := f.Geometry["type"].(string)
		if t == "LineString" || t == "MultiLineString" {
			if n, ok := f.Properties["name"].(string); ok && strings.TrimSpace(n) != "" {
				names[strings.TrimSpace(n)] = true
			}
		}
	}
	// 点位类型（v0.25.0）：<type> 在新格式里就是点位属性，直接落到 properties.type；
	// 旧格式（无 extensions、<type> 当归属列表）在归属匹配失败且不像列表时才当类型用，
	// 避免把历史上的 "6K,10K" 误显示成点位类型。
	for i := range fc.Features {
		props := fc.Features[i].Properties
		if v, ok := props["_pointType"].(string); ok {
			if s := strings.TrimSpace(v); s != "" {
				props["type"] = s
			}
			delete(props, "_pointType")
		}
		if v, ok := props["_legacyType"].(string); ok {
			raw := strings.TrimSpace(v)
			matched := false
			for _, c := range strings.Split(raw, ",") {
				if names[strings.TrimSpace(c)] {
					matched = true
					break
				}
			}
			if !matched && !strings.Contains(raw, ",") && KnownPointTypes[raw] {
				props["type"] = raw
			}
			delete(props, "_legacyType")
		}
	}
	for i := range fc.Features {
		raw, ok := fc.Features[i].Properties["_tracks"]
		if !ok {
			continue
		}
		delete(fc.Features[i].Properties, "_tracks")
		t, _ := fc.Features[i].Geometry["type"].(string)
		if t != "Point" {
			continue
		}
		var cands []string
		switch v := raw.(type) {
		case string:
			for _, s := range strings.Split(v, ",") {
				if s = strings.TrimSpace(s); s != "" {
					cands = append(cands, s)
				}
			}
		case []string:
			cands = v
		}
		var matched []string
		for _, c := range cands {
			if names[c] {
				matched = append(matched, c)
			}
		}
		if len(matched) > 0 {
			fc.Features[i].Properties["tracks"] = matched
		}
	}
}

// ---------- GPX ----------

// GPXTrailNS 是点位归属扩展的命名空间（导出写 xmlns:trail，导入时忽略命名空间前缀差异）。
const GPXTrailNS = "https://trailmap.app/ns/gpx"

type gpxPt struct {
	lat, lon float64
	name     string
	ele      float64
	hasEle   bool
	typ      string   // <type>：GPX 规范里的要素类型（点位属性，如 checkpoint）；旧文件曾被用来记归属
	refs     []string // <extensions><trail:trackRef>：点位归属轨迹（v0.24.0 起）
}

type gpxRte struct {
	name string
	pts  []gpxPt
}

type gpxTrk struct {
	name string
	segs [][]gpxPt
}

func parseGPX(data []byte) (*FeatureCollection, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	fc := &FeatureCollection{Type: "FeatureCollection"}

	var curWpt *gpxPt
	var curRte *gpxRte
	var curTrk *gpxTrk
	var curSeg *[]gpxPt
	var curPt *gpxPt
	var inWptExtensions bool // 是否位于 <wpt><extensions> 内
	var charBuf strings.Builder

	coord := func(p gpxPt) []float64 {
		if p.hasEle {
			return []float64{p.lon, p.lat, p.ele}
		}
		return []float64{p.lon, p.lat}
	}
	props := func(name string) map[string]any {
		return map[string]any{"name": strings.TrimSpace(name), "source": "gpx"}
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			charBuf.Reset()
			if curWpt != nil && strings.EqualFold(t.Name.Local, "extensions") {
				inWptExtensions = true
			}
			switch t.Name.Local {
			case "wpt", "rtept", "trkpt":
				p := gpxPt{}
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "lat":
						p.lat, _ = strconv.ParseFloat(a.Value, 64)
					case "lon":
						p.lon, _ = strconv.ParseFloat(a.Value, 64)
					}
				}
				curPt = &p
				if t.Name.Local == "wpt" {
					curWpt = curPt
				}
			case "rte":
				curRte = &gpxRte{}
			case "trk":
				curTrk = &gpxTrk{}
			case "trkseg":
				seg := []gpxPt{}
				curSeg = &seg
			}
		case xml.CharData:
			charBuf.Write(t)
		case xml.EndElement:
			txt := strings.TrimSpace(charBuf.String())
			switch t.Name.Local {
			case "name":
				switch {
				case curPt != nil:
					curPt.name = txt
				case curRte != nil:
					curRte.name = txt
				case curTrk != nil:
					curTrk.name = txt
				}
			case "ele":
				if curPt != nil {
					if v, err := strconv.ParseFloat(txt, 64); err == nil {
						curPt.ele = v
						curPt.hasEle = true
					}
				}
			case "extensions":
				inWptExtensions = false
			case "trackRef":
				// 只认当前 wpt 自己 extensions 里的 trackRef，避免与 trk 的扩展混淆
				if curWpt != nil && inWptExtensions && txt != "" {
					curWpt.refs = append(curWpt.refs, txt)
				}
			case "type":
				if curPt != nil {
					curPt.typ = txt
				}
			case "wpt":
				p := props(curWpt.name)
				// 归属候选（applyTrackAttribution 会过滤掉不存在的轨迹名）：
				// 优先 extensions/trail:trackRef（v0.24.0 新格式）；
				// 没有扩展时兼容旧文件里把 <type> 当归属列表的写法。
				typ := strings.TrimSpace(curWpt.typ)
				if len(curWpt.refs) > 0 {
					p["_tracks"] = strings.Join(curWpt.refs, ",")
					// 新格式下 <type> 是点位属性（v0.25.0）
					if typ != "" {
						p["_pointType"] = typ
					}
				} else if typ != "" {
					p["_tracks"] = typ
					p["_legacyType"] = typ // 兼容旧归属写法；applyTrackAttribution 再判定
				}
				fc.Features = append(fc.Features, feature(geom("Point", coord(*curWpt)), p))
				curWpt, curPt = nil, nil
				inWptExtensions = false
			case "rtept":
				if curRte != nil && curPt != nil {
					curRte.pts = append(curRte.pts, *curPt)
				}
				curPt = nil
			case "trkpt":
				if curSeg != nil && curPt != nil {
					*curSeg = append(*curSeg, *curPt)
				}
				curPt = nil
			case "trkseg":
				if curTrk != nil && curSeg != nil {
					curTrk.segs = append(curTrk.segs, *curSeg)
				}
				curSeg = nil
			case "rte":
				if curRte != nil && len(curRte.pts) >= 2 {
					var coords [][]float64
					for _, p := range curRte.pts {
						coords = append(coords, coord(p))
					}
					fc.Features = append(fc.Features, feature(geom("LineString", coords), props(curRte.name)))
				}
				curRte = nil
			case "trk":
				if curTrk != nil {
					// 一个 <trk> = 一条线路（trkseg 只是分段断点，不是独立线路）：
					// 忽略少于 2 点的 seg；单个有效 seg → LineString；
					// 多个有效 seg → 一个 MultiLineString（各 seg 独立坐标数组，保留断点不强行连接）
					var segs [][][]float64
					for _, seg := range curTrk.segs {
						if len(seg) < 2 {
							continue
						}
						var coords [][]float64
						for _, p := range seg {
							coords = append(coords, coord(p))
						}
						segs = append(segs, coords)
					}
					switch len(segs) {
					case 0:
					case 1:
						fc.Features = append(fc.Features, feature(geom("LineString", segs[0]), props(curTrk.name)))
					default:
						anySegs := make([]any, len(segs))
						for i, s := range segs {
							anySegs[i] = s
						}
						fc.Features = append(fc.Features, feature(geom("MultiLineString", anySegs), props(curTrk.name)))
					}
				}
				curTrk = nil
			}
		}
	}
	if len(fc.Features) == 0 {
		return nil, fmt.Errorf("GPX 中未解析到任何要素")
	}
	applyTrackAttribution(fc)
	return fc, nil
}

// ToJSON marshals the collection to a JSON string.
func (fc *FeatureCollection) ToJSON() (string, error) {
	b, err := json.Marshal(fc)
	return string(b), err
}
