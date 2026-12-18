// Package store 统一处理配置、任务租约、分页断点及证据读写。
package store

import (
	"context"
	_ "embed"
	"errors"
	"github.com/Wmm-available/bid-monitor/internal/core"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"time"
)

//go:embed schema.sql
var schema string

type DB struct{ *pgxpool.Pool }

var ErrLease = errors.New("任务已暂停或租约已转移")

type Job struct {
	ID, Generation int64
	Mode           string
	Start, End     time.Time
	Config         core.Settings
	Page           int
	Listed         bool
}

func Open(ctx context.Context) (*DB, error) {
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return nil, err
	}
	db := &DB{pool}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, schema); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO settings VALUES(1,$1) ON CONFLICT DO NOTHING", core.Defaults())
		return err
	})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return db, nil
}
func Live() bool { return os.Getenv("ESPIC_ENABLED") == "true" }
func (db *DB) Config(ctx context.Context) (s core.Settings, err error) {
	err = db.QueryRow(ctx, "SELECT body FROM settings WHERE id=1").Scan(&s)
	s.LiveEnabled = Live()
	s.KeyConfigured = os.Getenv("ZHIPU_API_KEY") != ""
	s.SMTPConfigured = os.Getenv("SMTP_PASSWORD") != ""
	return
}
func (db *DB) Configure(ctx context.Context, s core.Settings) error {
	s.KeyConfigured, s.LiveEnabled, s.SMTPConfigured = false, false, false
	_, err := db.Exec(ctx, "UPDATE settings SET body=$1 WHERE id=1", s)
	return err
}
func (db *DB) Create(ctx context.Context, mode string, s core.Settings, end time.Time, schedule string) (id int64, err error) {
	if mode != "demo" && mode != "live" {
		return 0, errors.New("未知任务类型")
	}
	state, msg := "queued", "等待执行"
	if mode == "live" && !Live() {
		state, msg = "blocked", "ESPIC 原站访问受限，未发送请求。平台恢复授权访问后启用原站采集并恢复任务。"
	}
	err = pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `INSERT INTO runs(mode,status,start_at,end_at,config,message,schedule_key)
 VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,'')) ON CONFLICT DO NOTHING RETURNING id`, mode, state, core.Window(end, s.Days), end, s, msg, schedule).Scan(&id)
		if e != nil {
			return e
		}
		return logTx(ctx, tx, id, msg)
	})
	return
}
func logTx(ctx context.Context, tx pgx.Tx, id int64, msg string) error {
	_, err := tx.Exec(ctx, "INSERT INTO run_logs(run_id,message) VALUES($1,$2)", id, msg)
	return err
}
func (db *DB) Change(ctx context.Context, id int64, state, msg string, old []string) error {
	return pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "UPDATE runs SET status=$1,message=$2,generation=generation+1,lease=null WHERE id=$3 AND status=ANY($4)", state, msg, id, old)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return ErrLease
		}
		return logTx(ctx, tx, id, msg)
	})
}

// 任务只在领取时持行锁。长耗时的网页、PDF 和模型操作不占数据库事务。
func (db *DB) Claim(ctx context.Context) (j Job, err error) {
	err = db.QueryRow(ctx, `UPDATE runs SET status='running',generation=generation+1,lease=now()+interval '90 seconds',message='正在采集'
 WHERE id=(SELECT id FROM runs WHERE status='queued' OR (status='running' AND lease<now())
 ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1)
 RETURNING id,generation,mode,start_at,end_at,config,page,listed`).Scan(&j.ID, &j.Generation, &j.Mode, &j.Start, &j.End, &j.Config, &j.Page, &j.Listed)
	return
}
func (db *DB) Heartbeat(ctx context.Context, j Job) bool {
	tag, err := db.Exec(ctx, "UPDATE runs SET lease=now()+interval '90 seconds' WHERE id=$1 AND generation=$2 AND status='running'", j.ID, j.Generation)
	return err == nil && tag.RowsAffected() == 1
}

// 所有写入都校验领取代次，防止旧进程在暂停、续跑或重启后写回过期数据。
func (db *DB) write(ctx context.Context, j Job, msg string, f func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "UPDATE runs SET message=$3 WHERE id=$1 AND generation=$2 AND status='running' AND lease>now()", j.ID, j.Generation, msg)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return ErrLease
		}
		if e = f(tx); e != nil {
			return e
		}
		return logTx(ctx, tx, j.ID, msg)
	})
}
func (db *DB) Finish(ctx context.Context, j Job, status, msg string) error {
	return db.write(ctx, j, msg, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE runs SET status=$1,lease=null WHERE id=$2", status, j.ID)
		return err
	})
}
func (db *DB) Page(ctx context.Context, j Job, items []core.Notice, hash string, last bool, msg string) error {
	return db.write(ctx, j, msg, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "INSERT INTO pages VALUES($1,$2,$3)", j.ID, j.Page+1, hash); e != nil {
			return e
		}
		for _, n := range items {
			if _, e := tx.Exec(ctx, `INSERT INTO notices(run_id,url,title,published) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, j.ID, n.URL, n.Title, n.Published); e != nil {
				return e
			}
		}
		_, e := tx.Exec(ctx, "UPDATE runs SET listed=$1,page=$2 WHERE id=$3", last, j.Page+1, j.ID)
		return e
	})
}
func (db *DB) Pending(ctx context.Context, id int64) (n core.Notice, err error) {
	err = db.QueryRow(ctx, "SELECT title,url,published FROM notices WHERE run_id=$1 AND NOT done ORDER BY id LIMIT 1", id).Scan(&n.Title, &n.URL, &n.Published)
	return
}
func (db *DB) Detail(ctx context.Context, j Job, n core.Notice, lots []core.Lot, gap, digest, msg string) error {
	return db.write(ctx, j, msg, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, "UPDATE notices SET done=true,gap=$1,digest=$2 WHERE run_id=$3 AND url=$4 RETURNING id", gap, digest, j.ID, n.URL).Scan(&id); err != nil {
			return err
		}
		for _, l := range lots {
			if _, e := tx.Exec(ctx, `INSERT INTO lots(notice_id,lot_no,title,scope,status,evidence,location,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (notice_id,lot_no,title) DO UPDATE
 SET scope=EXCLUDED.scope,status=EXCLUDED.status,evidence=EXCLUDED.evidence,
 location=EXCLUDED.location,reason=EXCLUDED.reason
 WHERE NOT EXISTS(SELECT 1 FROM review_log WHERE lot_id=lots.id)`, id, l.No, l.Title, l.Scope, l.Status, l.Evidence, l.Location, l.Reason); e != nil {
				return e
			}
		}
		return nil
	})
}
func (db *DB) Review(ctx context.Context, id int64, status, reason string) error {
	return pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		var prev string
		if e := tx.QueryRow(ctx, "SELECT status FROM lots WHERE id=$1 FOR UPDATE", id).Scan(&prev); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, "INSERT INTO review_log(lot_id,previous_status,status,reason) VALUES($1,$2,$3,$4)", id, prev, status, reason); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, "UPDATE lots SET status=$1,reason=$2 WHERE id=$3", status, "人工复核 · "+reason, id)
		return e
	})
}

type Log struct {
	Created time.Time `json:"created_at"`
	Message string    `json:"message"`
}

func (db *DB) Logs(ctx context.Context, id int64) ([]Log, error) {
	rows, e := db.Query(ctx, "SELECT created_at,message FROM run_logs WHERE run_id=$1 ORDER BY id DESC LIMIT 500", id)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Log])
}
func (db *DB) Runs(ctx context.Context) ([]core.Run, error) {
	rows, e := db.Query(ctx, "SELECT * FROM run_stats ORDER BY id DESC LIMIT 200")
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[core.Run])
}

type Reader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// 恢复只重排失败的详情任务，保留已完成的页面、标段及复核审计。
func (db *DB) Resume(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		msg := "从已保存的断点恢复"
		tag, e := tx.Exec(ctx, "UPDATE runs SET status='queued',message=$1,lease=null,generation=generation+1 WHERE id=$2 AND status IN ('paused','partial','failed','blocked')", msg, id)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return ErrLease
		}
		if _, e = tx.Exec(ctx, "UPDATE notices SET done=false WHERE run_id=$1 AND gap<>''", id); e != nil {
			return e
		}
		return logTx(ctx, tx, id, msg)
	})
}
func Run(ctx context.Context, r Reader, id int64) (core.Run, error) {
	rows, e := r.Query(ctx, "SELECT * FROM run_stats WHERE id=$1", id)
	if e != nil {
		return core.Run{}, e
	}
	return pgx.CollectOneRow(rows, pgx.RowToStructByPos[core.Run])
}
func Lots(ctx context.Context, r Reader, id int64) ([]core.Lot, error) {
	rows, e := r.Query(ctx, `SELECT l.id,n.title,n.url,n.published,l.lot_no,l.title,l.scope,l.status,l.evidence,l.location,l.reason
 FROM lots l JOIN notices n ON l.notice_id=n.id WHERE n.run_id=$1 ORDER BY l.id`, id)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[core.Lot])
}

// 报表使用同一数据库快照，避免复核恰好发生在统计和读取明细之间。
func (db *DB) Snapshot(ctx context.Context, id int64) (run core.Run, lots []core.Lot, err error) {
	err = pgx.BeginTxFunc(ctx, db.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var e error
		run, e = Run(ctx, tx, id)
		if e != nil {
			return e
		}
		lots, e = Lots(ctx, tx, id)
		return e
	})
	return
}
