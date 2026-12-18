package adapter

import (
	"context"
	"errors"
	"github.com/Wmm-available/bid-monitor/internal/core"
	"strings"
	"testing"
	"time"
)

func TestListCoverage(t *testing.T) {
	end := time.Date(2026, 12, 17, 9, 0, 0, 0, core.Beijing)
	start := core.Window(end, 7)
	if start.Format(time.DateTime) != "2026-12-11 00:00:00" {
		t.Fatal(start)
	}
	html := `<div class="newslist"><li><a href="/a.html">第一批集中采购</a><span>2026年12月11日</span></li>
 <li><a href="/b.html">第二批集中采购</a><span>2026-12-10</span></li></div>`
	p, e := ParseList(html, start, end, 1)
	if e != nil || len(p.Items) != 1 || p.Last || p.Items[0].URL != "https://ebid.espic.com.cn/a.html" {
		t.Fatal(p, e)
	}
	p, e = ParseList(strings.Replace(html, "12月11", "12月01", 1), start, end, 2)
	if e != nil || !p.Last || len(p.Items) != 0 {
		t.Fatal(p, e)
	}
	for _, bad := range []string{"", "请稍候", "<div>暂无数据</div>", strings.Replace(html, "/a.html", "javascript:void(0)", 1)} {
		if _, e := ParseList(bad, start, end, 1); !errors.Is(e, ErrLayout) {
			t.Errorf("页面异常却标成功 %v", e)
		}
	}
}
func TestWAF(t *testing.T) {
	for text, expect := range map[string]error{"WEB 应用防火墙 您的来源已被列入黑名单": ErrDenied, "输入计算结果": ErrVerify, "防护节点网关拦截": ErrDenied} {
		if _, e := ParseList(text, time.Time{}, time.Now(), 1); !errors.Is(e, expect) {
			t.Fatal(text, e)
		}
	}
	for _, raw := range []string{"https://evil.example/", "file:///tmp/secret", "//127.0.0.1/", "https://admin@ebid.espic.com.cn/", "#", "javascript:alert(1)"} {
		if resolve(core.SourceURL, raw) != "" {
			t.Error(raw)
		}
	}
}
func TestMergedCells(t *testing.T) {
	d := Demo{End: time.Now()}
	list, _ := d.List(context.Background(), 1)
	parts, e := d.Detail(context.Background(), list.Items[0])
	if e != nil || len(parts) != 1 || len(parts[0].Rows) != 3 {
		t.Fatal(parts, e)
	}
	if parts[0].Rows[1].No != "电气设备 / 02" {
		t.Fatal(parts[0].Rows)
	}
}
