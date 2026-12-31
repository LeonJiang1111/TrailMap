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
		"function orderedEntries()", "function entryLineLayerDef(", "function syncEntryLineLayers(", "visibleIds()",
		"makeOrderGrip('group'", "makeOrderGrip('child'", "row.dataset.groupId !== d.groupId",
		"function persistGroupsOrder()", "function applyOrderChange(", "savedOrder", "suppressOrderClick",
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
}
