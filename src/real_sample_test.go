package main

import (
	"encoding/json"
	"testing"

	"trail_map/internal/tiles"
)

// 真实 DEM 采样：示例 KML 起点（112.089483, 24.572661, 原始高程 260.73m）
func TestRealDEMSample(t *testing.T) {
	srv, err := tiles.New(tiles.MapsDir(), nil)
	if err != nil {
		t.Skipf("数据目录不可用: %v", err)
	}
	defer srv.Close()
	if !srv.HasDEM() {
		t.Skip("本地 DEM 不可用")
	}
	a := NewApp("", srv, "")
	out, err := a.SampleElevations(`[[112.089483,24.572661],[120.0,30.0]]`)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Elev   []*float64 `json:"elev"`
		Missed int        `json:"missed"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Elev[0] == nil {
		t.Fatal("广东境内点采样失败")
	}
	h := *res.Elev[0]
	t.Logf("起点 DEM 高程: %.1f m（原始轨迹值 260.7 m）", h)
	if h < 100 || h > 500 {
		t.Errorf("DEM 值 %.1f 与原始高程 260m 不同量级", h)
	}
	if res.Elev[1] != nil || res.Missed != 1 {
		t.Errorf("省外点应 missed, 得到 %v missed=%d", res.Elev[1], res.Missed)
	}
}
