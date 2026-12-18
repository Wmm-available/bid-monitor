-- API 与工作进程都可以启动迁移。事务级锁避免并发创建同一张表。
SELECT pg_advisory_xact_lock(85263410);
CREATE TABLE IF NOT EXISTS settings (id integer PRIMARY KEY CHECK (id=1), body jsonb NOT NULL);
CREATE TABLE IF NOT EXISTS runs (
 id bigserial PRIMARY KEY, mode text NOT NULL, status text NOT NULL, start_at timestamptz NOT NULL,
 end_at timestamptz NOT NULL, created_at timestamptz DEFAULT now(), config jsonb NOT NULL,
 page integer DEFAULT 0, listed boolean DEFAULT false, generation bigint NOT NULL DEFAULT 0,
 lease timestamptz, message text NOT NULL, schedule_key text UNIQUE
);
CREATE UNIQUE INDEX IF NOT EXISTS one_live ON runs(mode) WHERE mode='live' AND status IN ('queued','running','paused','blocked');
CREATE TABLE IF NOT EXISTS run_logs (
 id bigserial PRIMARY KEY, run_id bigint NOT NULL REFERENCES runs(id), created_at timestamptz DEFAULT now(), message text NOT NULL
);
CREATE INDEX IF NOT EXISTS logs_for_run ON run_logs(run_id,id);
CREATE TABLE IF NOT EXISTS pages (
 run_id bigint REFERENCES runs(id), page integer NOT NULL, fingerprint text NOT NULL,
 PRIMARY KEY(run_id,page), UNIQUE(run_id,fingerprint)
);
CREATE TABLE IF NOT EXISTS notices (
 id bigserial PRIMARY KEY, run_id bigint NOT NULL REFERENCES runs(id), url text NOT NULL, title text NOT NULL,
 published text NOT NULL, done boolean DEFAULT false, gap text NOT NULL DEFAULT '', digest text NOT NULL DEFAULT '',
 UNIQUE(run_id,url)
);
CREATE TABLE IF NOT EXISTS lots (
 id bigserial PRIMARY KEY, notice_id bigint NOT NULL REFERENCES notices(id), lot_no text NOT NULL, title text NOT NULL,
 scope text NOT NULL, status text NOT NULL CHECK (status IN ('hit','review','miss')), evidence text NOT NULL,
 location text NOT NULL, reason text NOT NULL, UNIQUE(notice_id,lot_no,title)
);
CREATE TABLE IF NOT EXISTS review_log (
 id bigserial PRIMARY KEY, lot_id bigint NOT NULL REFERENCES lots(id), previous_status text NOT NULL,
 status text NOT NULL, reason text NOT NULL, created_at timestamptz DEFAULT now()
);
CREATE TABLE IF NOT EXISTS mail_tests (
 id bigserial PRIMARY KEY, run_id bigint NOT NULL REFERENCES runs(id), digest text NOT NULL,
 created_at timestamptz DEFAULT now(), UNIQUE(run_id,digest)
);
-- 统计统一从持久化结果计算。人工复核、重试后无需维护易失配的计数器。
CREATE OR REPLACE VIEW run_stats AS SELECT r.id,r.mode,r.status,r.start_at,r.end_at,r.created_at,
 r.config->>'keyword' AS keyword,r.page,n.notices,n.details,l.lots,l.hits,l.reviews,
 n.gaps + CASE WHEN r.status IN ('blocked','failed','partial') AND NOT r.listed THEN 1 ELSE 0 END AS gaps,r.message
 FROM runs r CROSS JOIN LATERAL
 (SELECT count(*) AS notices,count(*) FILTER(WHERE done AND gap='') AS details,
 count(*) FILTER(WHERE gap<>'') AS gaps FROM notices WHERE run_id=r.id) n
 CROSS JOIN LATERAL
 (SELECT count(*) AS lots,count(*) FILTER(WHERE l.status='hit') AS hits,count(*) FILTER(WHERE l.status='review') AS reviews
 FROM notices n JOIN lots l ON l.notice_id=n.id WHERE n.run_id=r.id) l;
