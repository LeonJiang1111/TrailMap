package main

import (
	"os"
	"path/filepath"
	"testing"

	"trail_map/internal/elev"
	"trail_map/internal/tiles"
	"trail_map/internal/track"
)

// 真实 60K 轨迹：新管线（重采样+DEM+滞回）累计爬升应显著低于旧相邻点差值累加。
func TestReal60KProfileCompare(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "_demo", "2026云开山.gpx"))
	if err != nil {
		t.Skipf("测试 GPX 不可用: %v", err)
	}
	fc, err := track.Parse(data, "60k")
	if err != nil {
		t.Fatal(err)
	}
	var line [][]float64
	for _, f := range fc.Features {
		if f.Geometry["type"] == "LineString" && f.Properties["name"] == "60K" {
			for _, c := range f.Geometry["coordinates"].([][]float64) {
				line = append(line, c)
			}
		}
	}
	if len(line) < 100 {
		t.Skip("60K 轨迹未找到")
	}

	// 旧口径：原始高程相邻点差值累加
	old := 0.0
	for i := 1; i < len(line); i++ {
		if d := line[i][2] - line[i-1][2]; d > 0 {
			old += d
		}
	}

	srv, err := tiles.New(tiles.MapsDir(), nil)
	if err != nil {
		t.Skipf("数据目录不可用: %v", err)
	}
	defer srv.Close()
	a := NewApp("", srv, "")
	ac := elev.DefaultAnalysisCfg()
	p := elev.BuildProfile(line, a.elevSampler(), ac, true)
	newAsc := p.CumAscent[len(p.CumAscent)-1]

	// 旧口径 + DEM 逐点替换（无滤波）对照
	demNaive := 0.0
	prev := -1.0
	for _, c := range line {
		h, ok, _ := a.elevSampler().Sample(c[0], c[1])
		if !ok {
			continue
		}
		if prev >= 0 && h > prev {
			demNaive += h - prev
		}
		prev = h
	}

	t.Logf("60K: 旧原始高程=%.0f m, DEM无滤波=%.0f m, 新管线(重采样25m+滞回5m)=%.0f m", old, demNaive, newAsc)
	if newAsc >= demNaive {
		t.Errorf("新管线 %.0f 应低于 DEM 无滤波 %.0f", newAsc, demNaive)
	}
	// 该轨迹为真实起伏山地，默认参数（25m/5m）下约降 25%；
	// 加大参数可至约一半（resample 50m + hysteresis 10m → ~4880m，见灵敏度记录）
	if newAsc < 1000 || newAsc > 8000 {
		t.Errorf("60K 爬升 %.0f 超出合理量级", newAsc)
	}
}
