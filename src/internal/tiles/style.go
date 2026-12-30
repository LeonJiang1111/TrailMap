package tiles

import (
	"encoding/json"
	"strings"
)

// Style JSON is generated in Go so both styles share the common layer set.

type M = map[string]any

const srcName = "osm"

const (
	openMapTilesAttribution  = `<a href="https://openmaptiles.org/">© OpenMapTiles</a>`
	openStreetMapAttribution = `<a href="https://www.openstreetmap.org/copyright">© OpenStreetMap contributors</a>`
)

func localVectorAttribution(info *MapInfo) string {
	attr := strings.TrimSpace(info.Attribution)
	if attr == "" {
		return openMapTilesAttribution + " " + openStreetMapAttribution
	}
	if !strings.Contains(strings.ToLower(attr), "openmaptiles") {
		attr = openMapTilesAttribution + " " + attr
	}
	return attr
}

func layer(id, typ, sourceLayer string, minzoom float64, filter any, layout, paint M) M {
	l := M{
		"id":           id,
		"type":         typ,
		"source":       srcName,
		"source-layer": sourceLayer,
	}
	if minzoom > 0 {
		l["minzoom"] = minzoom
	}
	if filter != nil {
		l["filter"] = filter
	}
	if len(layout) > 0 {
		l["layout"] = layout
	}
	if len(paint) > 0 {
		l["paint"] = paint
	}
	return l
}

func nameField() any {
	return []any{"coalesce", []any{"get", "name"}, []any{"get", "name:en"}, ""}
}

func textLayout(font string, size any) M {
	return M{
		"text-field":          nameField(),
		"text-font":           []any{font},
		"text-size":           size,
		"text-max-width":      8,
		"text-optional":       true,
		"text-allow-overlap":  false,
		"symbol-placement":    "point",
		"text-anchor":         "center",
		"text-padding":        2,
		"text-line-height":    1.2,
		"text-letter-spacing": 0.01,
	}
}

func textPaint(color string, halo string, width float64) M {
	return M{"text-color": color, "text-halo-color": halo, "text-halo-width": width}
}

// commonLayers returns layers shared by all styles. When hillshade is true a
// hillshade layer is inserted above the land fills; when contour is true
// contour layers are appended above roads.
func commonLayers(hillshade, contour bool) []any {
	var layers []any

	layers = append(layers,
		M{"id": "background", "type": "background",
			"paint": M{"background-color": "#f2efe9"}},

		layer("landcover", "fill", "landcover", 0,
			[]any{"in", "class", "wood", "grass", "farmland", "sand", "rock", "ice", "wetland", "scrub"},
			nil,
			M{"fill-color": []any{"match", []any{"get", "class"},
				"wood", "#a0d8a0",
				"grass", "#cdebb0",
				"farmland", "#eef0d5",
				"sand", "#f5e9c9",
				"rock", "#e0ddd6",
				"ice", "#eef3f5",
				"wetland", "#d8ecd8",
				"scrub", "#c8e0b4",
				"#e8e8e0"},
				"fill-opacity": 0.7}),

		layer("landuse", "fill", "landuse", 5,
			[]any{"in", "class", "residential", "commercial", "industrial", "retail", "cemetery",
				"hospital", "school", "university", "stadium", "pitch", "playground", "railway", "quarry", "garages", "bus_station"},
			nil,
			M{"fill-color": []any{"match", []any{"get", "class"},
				"residential", "#e8e7e3",
				"commercial", "#f2dada",
				"industrial", "#ebdbe8",
				"retail", "#fad9d5",
				"cemetery", "#cbe0b8",
				"hospital", "#f8e1e8",
				"school", "#f5f0d8",
				"university", "#f5f0d8",
				"stadium", "#d0ecc0",
				"pitch", "#b8e2a8",
				"playground", "#dff2c8",
				"railway", "#e8e7e3",
				"quarry", "#ddd5c8",
				"bus_station", "#e8e7e3",
				"#eae9e4"},
				"fill-opacity": 0.6}),

		layer("park", "fill", "park", 0, nil, nil,
			M{"fill-color": "#b6e59e", "fill-opacity": 0.6}),
	)

	if hillshade {
		layers = append(layers, M{
			"id": "hillshade", "type": "hillshade", "source": "dem",
			"paint": M{
				"hillshade-exaggeration":        0.45,
				"hillshade-shadow-color":        "#5a6b7a",
				"hillshade-highlight-color":     "#ffffff",
				"hillshade-illumination-anchor": "viewport",
			},
		})
	}

	layers = append(layers,
		layer("water", "fill", "water", 0, nil, nil,
			M{"fill-color": "#a8cdf0"}),
		layer("waterway", "line", "waterway", 8, nil,
			M{"line-cap": "round", "line-join": "round"},
			M{"line-color": "#a8cdf0",
				"line-width": []any{"interpolate", []any{"linear"}, []any{"zoom"},
					8, 0.5, 13, 2, 18, 8}}),

		layer("aeroway-fill", "fill", "aeroway", 10,
			[]any{"==", "class", "runway"}, nil,
			M{"fill-color": "#e9e7e2"}),
		layer("aeroway-line", "line", "aeroway", 11, nil, nil,
			M{"line-color": "#c8c4bc",
				"line-width": []any{"interpolate", []any{"linear"}, []any{"zoom"},
					11, 1, 18, 12}}),

		layer("building", "fill", "building", 13, nil, nil,
			M{"fill-color": "#d9d0c9", "fill-outline-color": "#c2b8b0"}),

		// boundaries: national solid wide, provincial solid, lower dashed
		layer("boundary-country", "line", "boundary", 0,
			[]any{"all", []any{"<=", "admin_level", 2}, []any{"==", "maritime", 0}},
			M{"line-cap": "round", "line-join": "round"},
			M{"line-color": "#8d87a0",
				"line-width": []any{"interpolate", []any{"linear"}, []any{"zoom"}, 0, 1, 8, 2.5}}),
		layer("boundary-province", "line", "boundary", 2,
			[]any{"all", []any{"==", "admin_level", 4}, []any{"==", "maritime", 0}},
			M{"line-join": "round"},
			M{"line-color": "#9e9ab0",
				"line-width": []any{"interpolate", []any{"linear"}, []any{"zoom"}, 2, 0.75, 10, 2}}),
		layer("boundary-local", "line", "boundary", 4,
			[]any{"all", []any{">=", "admin_level", 5}, []any{"==", "maritime", 0}},
			M{"line-join": "round"},
			M{"line-color": "#b0aac0", "line-dasharray": []any{2, 1.5},
				"line-width": []any{"interpolate", []any{"linear"}, []any{"zoom"}, 4, 0.5, 12, 1.5}}),
	)

	// roads: casing then fill, grouped by class
	roadClasses := []struct {
		id    string
		class []string
		color string
		casng string
		w0    float64
		w12   float64
		w18   float64
	}{
		{"motorway", []string{"motorway"}, "#e892a2", "#dc8a9a", 1.2, 5, 18},
		{"trunk", []string{"trunk"}, "#f9b29c", "#e8a08a", 1.0, 4, 15},
		{"primary", []string{"primary"}, "#fcd6a4", "#e8c08a", 0.8, 3.5, 13},
		{"secondary", []string{"secondary"}, "#f7fabf", "#e0e2a8", 0.6, 3, 11},
		{"tertiary", []string{"tertiary"}, "#ffffff", "#cfcfcf", 0.5, 2.5, 10},
		{"minor", []string{"minor", "unclassified", "residential"}, "#ffffff", "#d8d8d8", 0.4, 2, 9},
		{"service", []string{"service"}, "#f4f4f0", "#dcdcd8", 0.3, 1.5, 7},
		{"path", []string{"path", "track", "cycleway", "footway", "bridleway", "steps", "pedestrian", "construction", "raceway", "corridor", "living_street"}, "#d8cfc4", "#c0b6aa", 0.3, 1, 3},
	}
	for _, rc := range roadClasses {
		cls := make([]any, 0, len(rc.class))
		for _, c := range rc.class {
			cls = append(cls, c)
		}
		filter := []any{"all",
			append([]any{"in", "class"}, cls...),
			[]any{"!=", "brunnel", "tunnel"}}
		widths := func(base float64) any {
			return []any{"interpolate", []any{"exponential", 1.5}, []any{"zoom"},
				5, base * rc.w0, 12, base * rc.w12, 18, base * rc.w18}
		}
		layers = append(layers,
			layer("road-casing-"+rc.id, "line", "transportation", 0, filter,
				M{"line-cap": "round", "line-join": "round"},
				M{"line-color": rc.casng, "line-width": widths(1.6), "line-gap-width": 0}),
			layer("road-"+rc.id, "line", "transportation", 0, filter,
				M{"line-cap": "round", "line-join": "round"},
				M{"line-color": rc.color, "line-width": widths(1.0)}),
		)
	}
	// tunnels rendered faintly on top
	layers = append(layers,
		layer("road-tunnel", "line", "transportation", 9,
			[]any{"==", "brunnel", "tunnel"},
			M{"line-cap": "round", "line-join": "round"},
			M{"line-color": "#d8d8d8", "line-opacity": 0.5,
				"line-width": []any{"interpolate", []any{"linear"}, []any{"zoom"}, 9, 1, 18, 10}}),
	)

	if contour {
		layers = append(layers,
			layer("contour", "line", "contour", 11,
				[]any{"!=", []any{"%", []any{"get", "ele"}, 100}, 0}, nil,
				M{"line-color": "#b08850", "line-width": 0.6, "line-opacity": 0.55}),
			layer("contour-index", "line", "contour", 9,
				[]any{"==", []any{"%", []any{"get", "ele"}, 100}, 0}, nil,
				M{"line-color": "#a07840", "line-width": 1.2, "line-opacity": 0.7}),
			layer("contour-label", "symbol", "contour", 12, nil,
				M{
					"symbol-placement": "line",
					"text-field":       []any{"concat", []any{"get", "ele"}, " m"},
					"text-font":        []any{"Noto Sans Regular"},
					"text-size":        9,
					"text-max-angle":   30,
				},
				M{"text-color": "#8a6a3a", "text-halo-color": "#f5efe6", "text-halo-width": 1.2}),
		)
	}

	// labels
	layers = append(layers,
		layer("aerodrome_label", "symbol", "aerodrome_label", 10, nil,
			textLayout("Noto Sans Regular", 10),
			textPaint("#6a5a8a", "#ffffff", 1.2)),
		layer("water_name", "symbol", "water_name", 12, nil,
			func() M { l := textLayout("Noto Sans Regular", 11); l["symbol-placement"] = "line"; return l }(),
			textPaint("#5a7ea8", "#e8f0f8", 1.2)),
		layer("transportation_name", "symbol", "transportation_name", 12, nil,
			M{
				"symbol-placement": "line",
				"text-field":       nameField(),
				"text-font":        []any{"Noto Sans Regular"},
				"text-size":        []any{"interpolate", []any{"linear"}, []any{"zoom"}, 12, 9, 18, 12},
				"text-max-angle":   30,
			},
			textPaint("#6b5d4f", "#ffffff", 1.2)),
		layer("housenumber", "symbol", "housenumber", 17, nil,
			func() M {
				l := textLayout("Noto Sans Regular", 9)
				l["text-field"] = []any{"get", "housenumber"}
				return l
			}(),
			textPaint("#8a8578", "#ffffff", 1)),
		layer("poi", "symbol", "poi", 13, nil,
			textLayout("Noto Sans Regular", 10),
			textPaint("#5a5a5a", "#ffffff", 1.2)),
		layer("mountain_peak", "symbol", "mountain_peak", 11, nil,
			func() M {
				l := textLayout("Noto Sans Regular", 10)
				l["text-field"] = []any{"concat", nameField(), "\n", []any{"coalesce", []any{"get", "ele"}, ""}, " m"}
				return l
			}(),
			textPaint("#6a4a2a", "#ffffff", 1.2)),

		// places: graded by class
		placeLayer("country", 0, 16, "Noto Sans Bold", 13, "#3a3a3a"),
		placeLayer("state", 2, 18, "Noto Sans Bold", 13, "#4a4a4a"),
		placeLayer("city", 4, 18, "Noto Sans Bold", 13, "#3a3a3a"),
		placeLayer("town", 8, 18, "Noto Sans Regular", 11, "#4a4a4a"),
		placeLayer("village", 10, 18, "Noto Sans Regular", 10, "#5a5a5a"),
		placeLayer("suburb", 12, 18, "Noto Sans Regular", 9, "#6a6a6a"),
	)
	return layers
}

func placeLayer(class string, minzoom float64, maxzoom float64, font string, size float64, color string) M {
	l := textLayout(font, []any{"interpolate", []any{"linear"}, []any{"zoom"}, minzoom, size - 2, 14, size + 2})
	l["text-max-width"] = 10
	lay := layer("place-"+class, "symbol", "place", minzoom,
		[]any{"==", "class", class}, l, textPaint(color, "#ffffff", 1.2))
	return lay
}

func styleJSON(name, baseURL, tilePath string, topo, hillshade bool, attribution string) []byte {
	return vectorStyleMaxZoom(name, baseURL, tilePath, topo, hillshade, 18, attribution)
}

func vectorStyleMaxZoom(name, baseURL, tilePath string, topo, hillshade bool, maxZoom int, attribution string) []byte {
	style := M{
		"version": 8,
		"name":    name,
		"glyphs":  baseURL + "/fonts/{fontstack}/{range}.pbf",
		"sources": M{
			srcName: M{
				"type":        "vector",
				"tiles":       []string{tilePath},
				"minzoom":     0,
				"maxzoom":     maxZoom,
				"attribution": attribution,
			},
		},
		"layers": commonLayers(topo && hillshade, topo),
	}
	if hillshade {
		style["sources"].(M)["dem"] = M{
			"type":     "raster-dem",
			"tiles":    []string{baseURL + "/dem/{z}/{x}/{y}.png"},
			"encoding": "mapbox",
			"minzoom":  0,
			"maxzoom":  13,
			"tileSize": 256,
		}
	}
	b, err := json.Marshal(style)
	if err != nil {
		panic(err)
	}
	return b
}

// StyleForMap generates the style for a discovered basemap.
// baseURL 为瓦片服务的绝对地址（如 http://127.0.0.1:54321）——MapLibre v5
// 不接受 style 对象中的相对 tiles/glyphs URL，必须绝对化。
// topo (contour layers) follows the mbtiles' vector_layers;
// hillshade/raster-dem 仅 topo 图且 DEM 可用时追加。
func StyleForMap(info *MapInfo, hasDEM bool, baseURL string) []byte {
	return styleJSON(info.Name, baseURL, baseURL+"/tiles/"+info.ID+"/{z}/{x}/{y}.pbf",
		info.hasContour, info.hasContour && hasDEM, localVectorAttribution(info))
}

// OnlineStyle 在线源样式：openfreemap 复用矢量图层集，栅图源为极简 raster style。
func OnlineStyle(src *OnlineSource, baseURL string) []byte {
	if src.Vector {
		return vectorStyleMaxZoom(src.Name, baseURL,
			baseURL+"/online/"+src.ID[len("online:"):]+"/{z}/{x}/{y}.pbf", false, false, src.MaxZoom, src.Attribution)
	}
	style := M{
		"version": 8,
		"name":    src.Name,
		"sources": M{
			"online": M{
				"type":        "raster",
				"tiles":       []string{baseURL + "/online/" + src.ID[len("online:"):] + "/{z}/{x}/{y}"},
				"tileSize":    256,
				"maxzoom":     src.MaxZoom,
				"attribution": src.Attribution,
			},
		},
		"layers": []any{
			M{"id": "background", "type": "background", "paint": M{"background-color": "#eef1f4"}},
			M{"id": "online", "type": "raster", "source": "online"},
		},
	}
	b, err := json.Marshal(style)
	if err != nil {
		panic(err)
	}
	return b
}
