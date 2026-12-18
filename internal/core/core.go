// Package core 定义采集、判定和报表共享的业务对象。
package core

import (
	"errors"
	"strings"
	"time"
	"unicode"
)

const SourceURL = "https://ebid.espic.com.cn/newgdtcms//category/bulletinListNew.html?dates=300&categoryId=2&tenderMethod=01&tabName=%E6%8B%9B%E6%A0%87%E4%BF%A1%E6%81%AF&page=1"
const ModelURL = "https://open.bigmodel.cn/api/paas/v4"

var Beijing = time.FixedZone("CST", 8*60*60)

type Settings struct {
	SourceURL      string `json:"source_url"`
	Interval       int    `json:"interval_ms"`
	Timeout        int    `json:"timeout_seconds"`
	Keyword        string `json:"keyword"`
	Days           int    `json:"days"`
	Schedule       bool   `json:"schedule_enabled"`
	At             string `json:"schedule_time"`
	Model          string `json:"model"`
	BaseURL        string `json:"base_url"`
	ModelEnabled   bool   `json:"model_enabled"`
	KeyConfigured  bool   `json:"key_configured"`
	LiveEnabled    bool   `json:"live_enabled"`
	SMTPHost       string `json:"smtp_host"`
	SMTPPort       int    `json:"smtp_port"`
	SMTPUser       string `json:"smtp_user"`
	From           string `json:"from"`
	Recipients     string `json:"recipients"`
	SMTPConfigured bool   `json:"smtp_configured"`
}

func Defaults() Settings {
	return Settings{SourceURL: SourceURL, Interval: 3000, Timeout: 45, Keyword: "储能", Days: 7, At: "08:30", Model: "glm-5.3-flash", BaseURL: ModelURL, SMTPPort: 465}
}
func (s Settings) Validate() error {
	if s.SourceURL != SourceURL || s.BaseURL != ModelURL {
		return errors.New("试点仅支持 ESPIC 原站与智谱标准 API")
	}
	if s.Interval < 1000 || s.Interval > 120000 || s.Timeout < 5 || s.Timeout > 180 || s.Days < 1 || s.Days > 30 {
		return errors.New("请求间隔应为 1000～120000 毫秒，超时 5～180 秒，窗口 1～30 天")
	}
	if Compact(s.Keyword) == "" || len([]rune(s.Keyword)) > 80 || s.Model == "" || len(s.Model) > 100 {
		return errors.New("请填写有效的关键词和模型名称")
	}
	if _, err := time.Parse("15:04", s.At); err != nil {
		return errors.New("执行时间应为 HH:mm")
	}
	if s.SMTPPort < 1 || s.SMTPPort > 65535 || strings.ContainsAny(s.From+s.Recipients+s.SMTPHost+s.SMTPUser+s.Keyword+s.Model, "\r\n\x00") {
		return errors.New("请检查端口和输入中的控制字符")
	}
	return nil
}

// 自然日窗口在创建任务时冻结，断点恢复不改变边界。
func Window(end time.Time, days int) time.Time {
	d := end.In(Beijing)
	return time.Date(d.Year(), d.Month(), d.Day()-days+1, 0, 0, 0, 0, Beijing)
}

type Run struct {
	ID      int64     `json:"id"`
	Mode    string    `json:"mode"`
	Status  string    `json:"status"`
	Start   time.Time `json:"start_at"`
	End     time.Time `json:"end_at"`
	Created time.Time `json:"created_at"`
	Keyword string    `json:"keyword"`
	Page    int       `json:"page"`
	Notices int       `json:"notices"`
	Details int       `json:"details"`
	Lots    int       `json:"lots"`
	Hits    int       `json:"hits"`
	Reviews int       `json:"reviews"`
	Gaps    int       `json:"gaps"`
	Message string    `json:"message"`
}
type Notice struct{ Title, URL, Published string }
type Lot struct {
	ID          int64  `json:"id"`
	NoticeTitle string `json:"notice_title"`
	URL         string `json:"url"`
	Published   string `json:"published"`
	No          string `json:"lot_no"`
	Title       string `json:"title"`
	Scope       string `json:"scope"`
	Status      string `json:"status"`
	Evidence    string `json:"evidence"`
	Location    string `json:"location"`
	Reason      string `json:"reason"`
}

func Compact(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '\u200b' {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// 仅在本采购单元的标题和范围中检索。公告总标题和投标人资格都不能单独构成证据。
func (l *Lot) Match(keyword string) {
	k := Compact(keyword)
	l.Status, l.Reason, l.Evidence = "miss", "标段名称和采购范围未命中", ""
	for i, field := range []string{l.Title, l.Scope} {
		if k != "" && strings.Contains(Compact(field), k) {
			l.Status, l.Reason, l.Evidence = "hit", []string{"标段名称命中", "采购范围命中"}[i], field
			return
		}
	}
	if k == "储能" {
		for _, word := range []string{"bess", "蓄能", "电池能量存储", "电力存储"} {
			for _, field := range []string{l.Title, l.Scope} {
				if strings.Contains(Compact(field), word) {
					l.Status, l.Reason, l.Evidence = "review", "近义表述待复核", field
					return
				}
			}
		}
	}
	if l.Title == "" || l.Scope == "" {
		l.Status, l.Reason = "review", "标段名称或采购范围缺失"
	}
}
