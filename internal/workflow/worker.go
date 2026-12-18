// Package workflow 将发现、详情解析与标段判定拆成可恢复的阶段。
package workflow

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/Wmm-available/bid-monitor/internal/adapter"
	"github.com/Wmm-available/bid-monitor/internal/core"
	"github.com/Wmm-available/bid-monitor/internal/llm"
	"github.com/Wmm-available/bid-monitor/internal/parser"
	"github.com/Wmm-available/bid-monitor/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func Serve(ctx context.Context, db *store.DB) {
	go schedule(ctx, db)
	// 两个独立执行槽，演示不会被原站慢请求拖住。原站并发由数据库唯一索引限制。
	for range 2 {
		go func() {
			for ctx.Err() == nil {
				j, err := db.Claim(ctx)
				if err == nil {
					execute(ctx, db, j)
					continue
				}
				if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
					log.Print("领取任务失败，稍后重试")
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}()
	}
	<-ctx.Done()
}
func schedule(ctx context.Context, db *store.DB) {
	for ctx.Err() == nil {
		now := time.Now().In(core.Beijing)
		s, err := db.Config(ctx)
		if err == nil && s.Schedule && s.At == now.Format("15:04") && store.Live() {
			_, err = db.Create(ctx, "live", s, now, now.Format("2006-01-02 15:04"))
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				log.Print("无法创建定时任务")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
}
func execute(parent context.Context, db *store.DB, j store.Job) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !db.Heartbeat(ctx, j) {
					cancel()
					return
				}
			}
		}
	}()
	var src adapter.Source = adapter.Demo{End: j.End}
	if j.Mode == "live" {
		if !store.Live() {
			db.Finish(ctx, j, "blocked", "原站任务已暂停，未发起请求")
			return
		}
		live, err := adapter.New(ctx, j.Config, j.Start, j.End)
		if err != nil {
			db.Finish(ctx, j, "failed", err.Error())
			return
		}
		defer live.Close()
		src = live
	}
	state, msg := process(ctx, db, &j, src)
	if ctx.Err() == nil {
		if e := db.Finish(ctx, j, state, msg); e != nil && !errors.Is(e, store.ErrLease) {
			log.Printf("任务 %d 保存状态失败", j.ID)
		}
	}
}
func stopped(err error) (string, string) {
	if errors.Is(err, adapter.ErrDenied) {
		return "blocked", adapter.ErrDenied.Error()
	}
	if errors.Is(err, adapter.ErrVerify) {
		return "paused", adapter.ErrVerify.Error()
	}
	var sql *pgconn.PgError
	if errors.As(err, &sql) && sql.Code == "23505" {
		return "partial", "翻页出现重复内容，请核对分页及列表完整性"
	}
	return "failed", "任务写入或采集失败，请检查运行环境后恢复"
}
func process(ctx context.Context, db *store.DB, j *store.Job, source adapter.Source) (string, string) {
	for !j.Listed {
		if j.Page >= 1000 {
			return "partial", "达到分页保护上限，窗口未完整核实"
		}
		if !db.Heartbeat(ctx, *j) {
			return "paused", "任务已暂停"
		}
		page, err := source.List(ctx, j.Page+1)
		if err != nil {
			if errors.Is(err, adapter.ErrVerify) || errors.Is(err, adapter.ErrDenied) {
				return stopped(err)
			}
			return "partial", fmt.Sprintf("第 %d 页未完成 · %s", j.Page+1, err)
		}
		msg := fmt.Sprintf("第 %d 页发现 %d 条窗口内公告", j.Page+1, len(page.Items))
		if err = db.Page(ctx, *j, page.Items, page.Fingerprint, page.Last, msg); err != nil {
			return stopped(err)
		}
		j.Page++
		j.Listed = page.Last
	}
	var model *llm.Client
	if j.Config.ModelEnabled && j.Mode == "live" {
		model, _ = llm.New(j.Config, os.Getenv("ZHIPU_API_KEY"))
	}
	for {
		if !db.Heartbeat(ctx, *j) {
			return "paused", "任务已暂停"
		}
		notice, err := db.Pending(ctx, j.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return stopped(err)
		}
		parts, err := source.Detail(ctx, notice)
		if errors.Is(err, adapter.ErrVerify) || errors.Is(err, adapter.ErrDenied) {
			return stopped(err)
		}
		lots, gap := Analyze(ctx, parts, j.Config.Keyword, model)
		if err != nil {
			gap = err.Error()
		}
		hash := sha256.New()
		for _, p := range parts {
			fmt.Fprint(hash, p.Text, "\n")
		}
		msg := fmt.Sprintf("%s · 提取 %d 个标段", notice.Title, len(lots))
		if gap != "" {
			msg += " · " + gap
		}
		if e := db.Detail(ctx, *j, notice, lots, gap, fmt.Sprintf("%x", hash.Sum(nil)), msg); e != nil {
			return stopped(e)
		}
	}
	r, err := store.Run(ctx, db, j.ID)
	if err != nil {
		return stopped(err)
	}
	if r.Gaps != 0 {
		return "partial", fmt.Sprintf("尚有 %d 份公告未完整核实，请查看日志", r.Gaps)
	}
	if j.Mode == "demo" {
		return "completed", "合成样本处理完成，未访问原站或调用模型"
	}
	return "completed", "窗口扫描结束，需与 ESPIC 原始清单独立核对后验收"
}

// 模型只补齐非标准结构。规则决定关键词命中，低证据质量不会被模型分数覆盖。
func Analyze(ctx context.Context, parts []parser.Section, keyword string, model *llm.Client) ([]core.Lot, string) {
	var result []core.Lot
	seen := map[string]int{}
	gap := ""
	for _, p := range parts {
		rows := p.Rows
		relevant := strings.Contains(core.Compact(p.Text), core.Compact(keyword)) || strings.Contains(p.Text, "标段") || strings.Contains(p.Text, "标包") || strings.Contains(p.Text, "招标范围")
		if (len(rows) == 0 || p.Incomplete) && relevant && model != nil {
			more, e := model.Extract(ctx, p)
			if e != nil {
				gap = e.Error()
			} else if len(more) > 0 {
				rows = append(rows, more...)
			}
		}
		if gap == "" && (p.Incomplete || len(rows) == 0 && relevant) {
			gap = "分包数据未完全识别，需核对原文"
		}
		for _, l := range rows {
			key := core.Compact(l.No) + "\x00" + core.Compact(l.Title)
			if idx, ok := seen[key]; ok {
				prior := result[idx]
				if prior.Scope == "" && l.Scope != "" {
					l.Match(keyword)
					result[idx] = l
				} else if l.Scope != "" && core.Compact(prior.Scope) != core.Compact(l.Scope) {
					gap = "同名标段的采购范围有冲突"
					result[idx].Status = "review"
					result[idx].Reason = gap
				}
				continue
			}
			l.Match(keyword)
			seen[key] = len(result)
			result = append(result, l)
		}
	}
	if len(result) == 0 && gap == "" {
		gap = "未提取到可核实标段，请核对原始正文或附件"
	}
	return result, gap
}
