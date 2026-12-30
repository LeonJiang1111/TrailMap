package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"trail_map/internal/track"
)

// 「简单累加」口径参考值（前端关态算法 = 原始坐标相邻差值累加）：
// 示例 KML 应回到约 3379/2917（v1.0.22 之前的数值）。
func TestNaiveAccumulationReference(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "救援队点位.kml"))
	if err != nil {
		t.Skipf("示例 KML 不可用: %v", err)
	}
	fc, err := track.Parse(data, "sample")
	if err != nil {
		t.Fatal(err)
	}
	var line [][]float64
	for _, f := range fc.Features {
		if f.Geometry["type"] == "LineString" {
			line = f.Geometry["coordinates"].([][]float64)
		}
	}
	if len(line) < 100 {
		t.Skip("示例轨迹线未找到")
	}
	asc, desc := naiveClimb(line)
	t.Logf("示例 KML 简单累加: 爬升 %.0f / 下降 %.0f", asc, desc)
	if math.Abs(asc-3379) > 30 || math.Abs(desc-2917) > 30 {
		t.Errorf("简单累加应为约 3379/2917, 得到 %.0f/%.0f", asc, desc)
	}
}

// naiveClimb 与前端关态算法等价：相邻点高程差值累加。
func naiveClimb(coords [][]float64) (asc, desc float64) {
	for i := 1; i < len(coords); i++ {
		d := coords[i][2] - coords[i-1][2]
		if d > 0 {
			asc += d
		} else {
			desc -= d
		}
	}
	return
}

// 云开山 60K 简单累加参考值（≈5023）。
func TestNaiveAccumulation60K(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "2026云开山.gpx"))
	if err != nil {
		t.Skipf("测试 GPX 不可用: %v", err)
	}
	fc, err := track.Parse(data, "60k")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fc.Features {
		if f.Geometry["type"] == "LineString" && f.Properties["name"] == "60K" {
			asc, desc := naiveClimb(f.Geometry["coordinates"].([][]float64))
			t.Logf("60K 简单累加: 爬升 %.0f / 下降 %.0f", asc, desc)
			if math.Abs(asc-5023) > 50 || math.Abs(desc-5023) > 50 {
				t.Errorf("60K 简单累加应约 5023, 得到 %.0f/%.0f", asc, desc)
			}
			return
		}
	}
	t.Skip("60K 轨迹未找到")
}
