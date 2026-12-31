package main

import (
	"os"
	"strings"
	"testing"
)

func TestOrderWiring(t *testing.T) {
	js, err := os.ReadFile("frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{
		"function orderedEntries()", "function entryLineLayerDef(", "function syncEntryLineLayers(", "visibleIds()", "__entryLineOrderKey",
		"makeOrderGrip('group'", "makeOrderGrip('child'", "row.dataset.groupId !== d.groupId",
		"function persistGroupsOrder()", "function applyOrderChange(", "savedOrder", "suppressOrderClick", "const targetId = Number(target.id)",
		"for (const ce of orderedEntries())", "for (const e of orderedEntries())",
	} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("排序与独立图层接线缺少 %q", frag)
		}
	}
	for _, file := range []string{"pins.go", "frontend/bindings/trail_map/app.js"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "SessionReorderGroups") {
			t.Errorf("%s 缺少 SessionReorderGroups", file)
		}
	}
	task, err := os.ReadFile("Taskfile.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(task), `APP_NAME: "TrailMap"`) {
		t.Error("构建产物名称应为 TrailMap.app / TrailMap.exe")
	}
}
