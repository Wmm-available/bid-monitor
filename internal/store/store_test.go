package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/Wmm-available/bid-monitor/internal/core"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"time"
)

// 仅使用显式选择的测试库，临时模式与业务表相互隔离。
func TestLeaseAndResume(t *testing.T) {
	if os.Getenv("BID_DB_TEST") != "1" {
		t.Skip("仅在显式启用数据库测试时执行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, e := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if e != nil {
		t.Fatal("缺少数据库连接")
	}
	name := fmt.Sprintf("bid_test_%d", time.Now().UnixNano())
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if _, e = p.Exec(ctx, "CREATE SCHEMA "+name); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if strings.HasPrefix(name, "bid_test_") {
			if _, e := p.Exec(ctx, "DROP SCHEMA "+name+" CASCADE"); e != nil {
				t.Error(e)
			}
		}
	}()
	if _, e = p.Exec(ctx, schema); e != nil {
		t.Fatal(e)
	}
	db := &DB{p}
	key, e := db.Create(ctx, "demo", core.Defaults(), time.Now(), "")
	if e != nil {
		t.Fatal(e)
	}
	j, e := db.Claim(ctx)
	if e != nil {
		t.Fatal(e)
	}
	n := core.Notice{URL: "demo://1", Title: "测试公告", Published: "2026-01-01"}
	if e = db.Page(ctx, j, []core.Notice{n, n}, "first", false, "第一页"); e != nil {
		t.Fatal(e)
	}
	if e = db.Change(ctx, key, "paused", "暂停", []string{"running"}); e != nil {
		t.Fatal(e)
	}
	if e = db.Resume(ctx, key); e != nil {
		t.Fatal(e)
	}
	next, e := db.Claim(ctx)
	if e != nil || next.Page != 1 || next.Generation == j.Generation {
		t.Fatal(next, e)
	}
	if e = db.Finish(ctx, j, "completed", "不可见"); !errors.Is(e, ErrLease) {
		t.Fatal("过期执行者错误完成任务")
	}
	if e = db.Page(ctx, next, []core.Notice{n}, "first", true, "重复页面"); e == nil {
		t.Fatal("重复页未拦截")
	}
	if e = db.Detail(ctx, next, n, []core.Lot{{No: "01", Title: "储能", Status: "hit"}}, "", "sample", "详情"); e != nil {
		t.Fatal(e)
	}
	r, rows, e := db.Snapshot(ctx, key)
	if e != nil || r.Notices != 1 || r.Hits != 1 || len(rows) != 1 {
		t.Fatal(r, e)
	}
	if e = db.Review(ctx, rows[0].ID, "miss", "复核"); e != nil {
		t.Fatal(e)
	}
	r, e = Run(ctx, db, key)
	if e != nil || r.Hits != 0 {
		t.Fatal(r, e)
	}
}
