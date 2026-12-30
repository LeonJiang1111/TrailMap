package main

import (
	"fmt"
	"math"

	"github.com/xuri/excelize/v2"
)

// AnalysisRow 轨迹分析表的一行（前端计算好后传入）。
type AnalysisRow struct {
	Name      string   `json:"name"`
	Ele       *float64 `json:"ele"` // nil → --
	SegKm     float64  `json:"segKm"`
	AccKm     float64  `json:"accKm"`
	SegAsc    float64  `json:"segAsc"`
	SegDesc   float64  `json:"segDesc"`
	TotalAsc  float64  `json:"totalAsc"`
	TotalDesc float64  `json:"totalDesc"`
}

var analysisHeader = []string{"点位", "海拔(m)", "分段距离(公里)", "累计距离(公里)", "分段爬升(米)", "分段下降(米)", "累计爬升(米)", "累计下降(米)"}

// analysisDisclaimer 说明行文本（含软件名称与版本号）。
func analysisDisclaimer() string {
	return fmt.Sprintf("本表由 TrailMap %s 根据导入的轨迹、点位及分析参数计算生成，非官方发布数据。受原始数据精度和计算模型影响，结果可能存在偏差，仅供路线规划与赛事分析参考。", Version)
}

// BuildAnalysisSheet 生成分析 sheet：表头 + 数据行 + 合并说明行（自动换行）。
func BuildAnalysisSheet(f *excelize.File, rows []AnalysisRow) error {
	sheet := f.GetSheetName(0)
	for i, h := range analysisHeader {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellStr(sheet, cell, h); err != nil {
			return err
		}
	}
	for r, row := range rows {
		y := r + 2
		set := func(col int, v any) error {
			cell, _ := excelize.CoordinatesToCellName(col, y)
			switch x := v.(type) {
			case string:
				return f.SetCellStr(sheet, cell, x)
			case float64:
				return f.SetCellFloat(sheet, cell, x, -1, 64)
			}
			return nil
		}
		ele := "--"
		if row.Ele != nil {
			ele = fmt.Sprintf("%.0f", *row.Ele)
		}
		vals := []any{
			row.Name, ele,
			math.Round(row.SegKm*10) / 10, math.Round(row.AccKm*10) / 10,
			math.Round(row.SegAsc), math.Round(row.SegDesc),
			math.Round(row.TotalAsc), math.Round(row.TotalDesc),
		}
		for c, v := range vals {
			if err := set(c+1, v); err != nil {
				return err
			}
		}
	}
	// 说明行：合并整行 + 自动换行 + 足够行高，确保整段文字可见
	disclaimerRow := len(rows) + 3
	lastCol, _ := excelize.ColumnNumberToName(len(analysisHeader))
	wrapStyle, err := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"},
	})
	if err != nil {
		return err
	}
	if err := f.SetCellStr(sheet, fmt.Sprintf("A%d", disclaimerRow), analysisDisclaimer()); err != nil {
		return err
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", disclaimerRow), fmt.Sprintf("%s%d", lastCol, disclaimerRow)); err != nil {
		return err
	}
	if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", disclaimerRow), fmt.Sprintf("%s%d", lastCol, disclaimerRow), wrapStyle); err != nil {
		return err
	}
	return f.SetRowHeight(sheet, disclaimerRow, 72)
}
