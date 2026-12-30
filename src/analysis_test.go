package main

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestBuildAnalysisSheet(t *testing.T) {
	ele := func(v float64) *float64 { return &v }
	rows := []AnalysisRow{
		{Name: "起点", Ele: ele(260), SegKm: 0, AccKm: 0, SegAsc: 0, SegDesc: 0, TotalAsc: 0, TotalDesc: 0},
		{Name: "中途", Ele: ele(500), SegKm: 2.54, AccKm: 2.54, SegAsc: 240, SegDesc: 0, TotalAsc: 240, TotalDesc: 0},
		{Name: "终点", Ele: ele(723), SegKm: 5.66, AccKm: 8.2, SegAsc: 300, SegDesc: 77, TotalAsc: 540, TotalDesc: 77},
	}
	f := excelize.NewFile()
	defer f.Close()
	if err := BuildAnalysisSheet(f, rows); err != nil {
		t.Fatal(err)
	}
	sheet := f.GetSheetName(0)

	// 表头 8 列
	if len(analysisHeader) != 8 {
		t.Fatalf("表头应为 8 列, 得到 %d", len(analysisHeader))
	}
	if analysisHeader[6] != "累计爬升(米)" || analysisHeader[7] != "累计下降(米)" {
		t.Errorf("表头后两列错误: %v", analysisHeader[6:])
	}
	for i, h := range analysisHeader {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		v, _ := f.GetCellValue(sheet, cell)
		if v != h {
			t.Errorf("表头 %s = %q, 期望 %q", cell, v, h)
		}
	}
	// 首行分段为 0；累计递增；末行累计=总长
	read := func(col, row int) string {
		cell, _ := excelize.CoordinatesToCellName(col, row)
		v, _ := f.GetCellValue(sheet, cell)
		return v
	}
	if read(3, 2) != "0" || read(4, 2) != "0" {
		t.Errorf("首行分段/累计应为 0, 得到 %s/%s", read(3, 2), read(4, 2))
	}
	var prev float64
	for r := 0; r < len(rows); r++ {
		var acc float64
		fmt.Sscanf(read(4, r+2), "%g", &acc)
		if acc < prev {
			t.Errorf("累计距离第 %d 行 %.2f 未递增", r, acc)
		}
		prev = acc
	}
	last := 0.0
	for _, row := range rows {
		last += row.SegKm
	}
	var gotLast float64
	fmt.Sscanf(read(4, len(rows)+1), "%g", &gotLast)
	if math.Abs(gotLast-math.Round(last*10)/10) > 0.05 {
		t.Errorf("末行累计 %.2f 与分段之和 %.2f 不符", gotLast, last)
	}
	// 说明行含新品牌与裸版本号，不含作者信息
	disclaimer := read(1, len(rows)+3)
	if !strings.Contains(disclaimer, "TrailMap "+Version) || strings.Contains(disclaimer, "高烧") || strings.Contains(disclaimer, "TrailMap v") {
		t.Errorf("说明行品牌、版本或作者信息错误: %q", disclaimer)
	}
	if !strings.Contains(disclaimer, "仅供路线规划与赛事分析参考") {
		t.Errorf("说明行内容不完整: %q", disclaimer)
	}
	// 说明行合并范围 A?:H?（8 列）且自动换行
	merges, err := f.GetMergeCells(sheet)
	if err != nil || len(merges) != 1 {
		t.Fatalf("期望 1 个合并单元格, 得到 %v %v", merges, err)
	}
	endCol, _, err := excelize.SplitCellName(merges[0].GetEndAxis())
	if err != nil || endCol != "H" {
		t.Errorf("合并末列应为 H, 得到 %s", merges[0].GetEndAxis())
	}
	styleID, err := f.GetCellStyle(sheet, merges[0].GetStartAxis())
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.GetStyle(styleID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Alignment == nil || !st.Alignment.WrapText {
		t.Error("说明行未设置自动换行")
	}
	height, err := f.GetRowHeight(sheet, len(rows)+3)
	if err != nil || height < 60 {
		t.Errorf("说明行行高应 >=60, 得到 %v (err=%v)", height, err)
	}
}
