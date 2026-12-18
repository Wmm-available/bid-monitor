// Package httpapi 为 React 工作台提供同源 JSON 接口和事件流。
package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Wmm-available/bid-monitor/internal/core"
	"github.com/Wmm-available/bid-monitor/internal/llm"
	"github.com/Wmm-available/bid-monitor/internal/report"
	"github.com/Wmm-available/bid-monitor/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func fail(c *gin.Context, code int, msg string) { c.AbortWithStatusJSON(code, gin.H{"error": msg}) }
func reply(c *gin.Context, v any, e error) {
	var sql *pgconn.PgError
	switch {
	case e == nil:
		c.JSON(200, v)
	case errors.Is(e, pgx.ErrNoRows):
		fail(c, 404, "记录不存在")
	case errors.Is(e, store.ErrLease) || errors.As(e, &sql) && sql.Code == "23505":
		fail(c, 409, "任务状态已变化或尚有未完成的原站任务")
	default:
		fail(c, 500, "操作失败，请检查服务及数据库状态")
	}
}
func id(c *gin.Context) int64 { v, _ := strconv.ParseInt(c.Param("id"), 10, 64); return v }

// 本地单用户版本仅映射环回端口。拒绝其他页面的跨站写请求。
func protect(c *gin.Context) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
		origin := c.GetHeader("Origin")
		u, e := url.Parse(origin)
		if c.GetHeader("Sec-Fetch-Site") == "cross-site" || origin != "" && (e != nil || u.Host != c.Request.Host) || c.ContentType() != "application/json" {
			fail(c, 403, "仅允许同源 JSON 请求")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	}
	c.Next()
}
func Router(db *store.DB, web string) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	g := gin.New()
	g.Use(gin.Recovery(), protect)
	g.GET("/healthz", func(c *gin.Context) {
		if db.Ping(c.Request.Context()) != nil {
			fail(c, 503, "数据库不可用")
			return
		}
		c.JSON(200, gin.H{"status": "ok"})
	})
	a := g.Group("/api/v1")
	a.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	a.GET("/settings", func(c *gin.Context) { s, e := db.Config(c.Request.Context()); reply(c, s, e) })
	a.PUT("/settings", func(c *gin.Context) {
		var s core.Settings
		if c.ShouldBindJSON(&s) != nil {
			fail(c, 400, "配置格式错误")
			return
		}
		s.Keyword = strings.TrimSpace(s.Keyword)
		s.Model = strings.TrimSpace(s.Model)
		if e := s.Validate(); e != nil {
			fail(c, 400, e.Error())
			return
		}
		ctx := c.Request.Context()
		if e := db.Configure(ctx, s); e != nil {
			reply(c, nil, e)
			return
		}
		s, e := db.Config(ctx)
		reply(c, s, e)
	})
	a.POST("/model/test", func(c *gin.Context) {
		ctx := c.Request.Context()
		s, e := db.Config(ctx)
		if e != nil {
			reply(c, nil, e)
			return
		}
		client, e := llm.New(s, os.Getenv("ZHIPU_API_KEY"))
		if e != nil {
			fail(c, 422, e.Error())
			return
		}
		if e = client.Test(ctx); e != nil {
			fail(c, 502, e.Error())
			return
		}
		c.JSON(200, gin.H{"message": "智谱连接和结构化证据校验通过"})
	})
	a.GET("/runs", func(c *gin.Context) { r, e := db.Runs(c.Request.Context()); reply(c, r, e) })
	a.POST("/runs", func(c *gin.Context) {
		var req struct {
			Mode string `json:"mode"`
		}
		if c.ShouldBindJSON(&req) != nil || (req.Mode != "demo" && req.Mode != "live") {
			fail(c, 400, "请选择演示或原站采集")
			return
		}
		ctx := c.Request.Context()
		s, e := db.Config(ctx)
		if e != nil {
			reply(c, nil, e)
			return
		}
		key, e := db.Create(ctx, req.Mode, s, time.Now(), "")
		if errors.Is(e, pgx.ErrNoRows) {
			fail(c, 409, "已有原站任务，需先恢复或处理现有任务")
			return
		}
		if e != nil {
			reply(c, nil, e)
			return
		}
		r, e := store.Run(ctx, db, key)
		if e != nil {
			reply(c, nil, e)
			return
		}
		c.JSON(202, r)
	})
	a.GET("/runs/:id", func(c *gin.Context) { r, e := store.Run(c.Request.Context(), db, id(c)); reply(c, r, e) })
	a.GET("/runs/:id/lots", func(c *gin.Context) { r, e := store.Lots(c.Request.Context(), db, id(c)); reply(c, r, e) })
	a.GET("/runs/:id/logs", func(c *gin.Context) { r, e := db.Logs(c.Request.Context(), id(c)); reply(c, r, e) })
	a.GET("/runs/:id/events", func(c *gin.Context) { events(c, db) })
	a.POST("/runs/:id/pause", func(c *gin.Context) {
		ctx := c.Request.Context()
		key := id(c)
		if err := db.Change(ctx, key, "paused", "操作员暂停任务", []string{"queued", "running"}); err != nil {
			reply(c, nil, err)
			return
		}
		r, e := store.Run(ctx, db, key)
		reply(c, r, e)
	})
	a.POST("/runs/:id/resume", func(c *gin.Context) {
		ctx := c.Request.Context()
		key := id(c)
		r, e := store.Run(ctx, db, key)
		if e != nil {
			reply(c, nil, e)
			return
		}
		if r.Mode == "live" && !store.Live() {
			fail(c, 409, "原站受阻，恢复授权后才能启用 ESPIC_ENABLED")
			return
		}
		if e = db.Resume(ctx, key); e != nil {
			reply(c, nil, e)
			return
		}
		r, e = store.Run(ctx, db, key)
		reply(c, r, e)
	})
	a.POST("/lots/:id/review", func(c *gin.Context) {
		var req struct{ Status, Reason string }
		if c.ShouldBindJSON(&req) != nil || (req.Status != "hit" && req.Status != "miss") || strings.TrimSpace(req.Reason) == "" || len([]rune(req.Reason)) > 300 {
			fail(c, 400, "请选择判定并提供 1～300 字理由")
			return
		}
		e := db.Review(c.Request.Context(), id(c), req.Status, strings.TrimSpace(req.Reason))
		reply(c, gin.H{"message": "已保存复核记录"}, e)
	})
	a.GET("/runs/:id/report.xlsx", func(c *gin.Context) { export(c, db, false) })
	a.POST("/runs/:id/mail-test", func(c *gin.Context) { export(c, db, true) })
	g.Static("/assets", web+"/assets")
	g.GET("/", func(c *gin.Context) { c.File(web + "/index.html") })
	return g
}

func events(c *gin.Context, db *store.DB) {
	ctx := c.Request.Context()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	c.Header("Content-Type", "text/event-stream")
	c.Header("X-Accel-Buffering", "no")
	for {
		r, e := store.Run(ctx, db, id(c))
		if e != nil {
			return
		}
		data, _ := json.Marshal(r)
		if _, e = fmt.Fprintf(c.Writer, "data: %s\n\n", data); e != nil {
			return
		}
		c.Writer.Flush()
		if r.Status != "running" && r.Status != "queued" {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func export(c *gin.Context, db *store.DB, mail bool) {
	ctx := c.Request.Context()
	r, lots, e := db.Snapshot(ctx, id(c))
	if e != nil {
		reply(c, nil, e)
		return
	}
	if r.Status == "running" || r.Status == "queued" {
		fail(c, 409, "请等待当前批次结束")
		return
	}
	book, e := report.Excel(r, lots)
	if e != nil {
		fail(c, 500, "生成 Excel 失败")
		return
	}
	if !mail {
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=bid-monitor-%d.xlsx", r.ID))
		c.Data(200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", book)
		return
	}
	// 幂等键来自业务快照，不依赖 Excel 文件打包时间或 MIME 的随机分隔符。
	snapshot, _ := json.Marshal([]any{r, lots})
	digest := fmt.Sprintf("%x", sha256.Sum256(snapshot))
	msg, e := report.Message(r, book)
	if e != nil {
		fail(c, 500, "生成模拟邮件失败")
		return
	}
	sent, e := simulate(ctx, db, r.ID, digest, msg)
	if e != nil {
		fail(c, 500, "模拟 SMTP 校验失败")
		return
	}
	text := "模拟 SMTP 已接收 Excel，无外部邮件发送"
	if !sent {
		text = "此快照已模拟投递，无需重复发送"
	}
	c.JSON(200, gin.H{"message": text})
}
func simulate(ctx context.Context, db *store.DB, id int64, digest string, msg []byte) (bool, error) {
	sent := false
	e := pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "INSERT INTO mail_tests(run_id,digest) VALUES($1,$2) ON CONFLICT DO NOTHING", id, digest)
		if e != nil || tag.RowsAffected() == 0 {
			return e
		}
		sent = true
		return report.Simulate(msg)
	})
	return sent, e
}
