package track

import (
	"os"
	"path/filepath"
	"testing"
)

// 多轨迹 GPX：3 条 trk（15K/30K/60K）+ 86 个 wpt。
func TestParseMultiTrackGPX(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "2026云开山.gpx"))
	if err != nil {
		t.Skipf("测试 GPX 不可用: %v", err)
	}
	fc, err := Parse(data, "2026云开山.gpx")
	if err != nil {
		t.Fatal(err)
	}
	var pts, lines int
	names := map[string]bool{}
	for _, f := range fc.Features {
		switch f.Geometry["type"] {
		case "Point":
			pts++
		case "LineString":
			lines++
			names[f.Properties["name"].(string)] = true
		}
	}
	if pts != 86 || lines != 3 {
		t.Fatalf("期望 86 点 + 3 线, 得到 %d 点 + %d 线", pts, lines)
	}
	for _, n := range []string{"15K", "30K", "60K"} {
		if !names[n] {
			t.Errorf("缺少轨迹 %s", n)
		}
	}
}

// Round-trip 该 GPX：写出再解析保持一致。
func TestRoundTripMultiTrackGPX(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "2026云开山.gpx"))
	if err != nil {
		t.Skipf("测试 GPX 不可用: %v", err)
	}
	fc, err := Parse(data, "2026云开山.gpx")
	if err != nil {
		t.Fatal(err)
	}
	out, err := Write(fc, "gpx")
	if err != nil {
		t.Fatal(err)
	}
	fc2, err := Parse(out, "rt.gpx")
	if err != nil {
		t.Fatal(err)
	}
	var p1, l1, p2, l2 int
	for _, f := range fc.Features {
		if f.Geometry["type"] == "Point" {
			p1++
		} else if f.Geometry["type"] == "LineString" {
			l1++
		}
	}
	for _, f := range fc2.Features {
		if f.Geometry["type"] == "Point" {
			p2++
		} else if f.Geometry["type"] == "LineString" {
			l2++
		}
	}
	if p1 != p2 || l1 != l2 {
		t.Fatalf("round-trip 不一致: %d/%d 点, %d/%d 线", p1, p2, l1, l2)
	}
}
