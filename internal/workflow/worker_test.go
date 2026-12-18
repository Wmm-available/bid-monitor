package workflow

import (
	"context"
	"github.com/Wmm-available/bid-monitor/internal/adapter"
	"github.com/Wmm-available/bid-monitor/internal/parser"
	"testing"
	"time"
)

func TestKeywordAtLotLevel(t *testing.T) {
	src := adapter.Demo{End: time.Now()}
	ctx := context.Background()
	var states []string
	for page := 1; page <= 2; page++ {
		list, _ := src.List(ctx, page)
		parts, _ := src.Detail(ctx, list.Items[0])
		rows, gap := Analyze(ctx, parts, "储能", nil)
		if gap != "" {
			t.Fatal(gap)
		}
		for _, l := range rows {
			states = append(states, l.Status)
			if l.Status == "hit" && l.Evidence == "" {
				t.Fatal("证据缺失")
			}
		}
	}
	expected := []string{"hit", "miss", "review", "hit"}
	if len(states) != len(expected) {
		t.Fatal(states)
	}
	for i, s := range states {
		if s != expected[i] {
			t.Fatal(states)
		}
	}
}
func TestConflictOrGap(t *testing.T) {
	p := parser.Text("标段名称：电力工程\n招标范围：储能设备", "第 1 页")
	q := parser.Text("标段名称：电力工程\n招标范围：办公家具", "第 2 页")
	l, gap := Analyze(context.Background(), []parser.Section{p, q}, "储能", nil)
	if gap == "" || len(l) != 1 || l[0].Status != "review" {
		t.Fatal(gap, l)
	}
	if _, gap = Analyze(context.Background(), nil, "储能", nil); gap == "" {
		t.Fatal("无正文应报告缺口")
	}
}
