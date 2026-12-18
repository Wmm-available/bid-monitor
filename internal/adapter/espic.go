// Package adapter 封装原站页面，业务层不拼接私有接口，也不会替用户完成验证。
package adapter

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/PuerkitoBio/goquery"
	"github.com/Wmm-available/bid-monitor/internal/core"
	"github.com/Wmm-available/bid-monitor/internal/parser"
	"github.com/chromedp/chromedp"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var ErrDenied = errors.New("ESPIC 明确拒绝访问，已停止本站任务")
var ErrVerify = errors.New("需要在授权的浏览器会话中人工验证")
var ErrLayout = errors.New("页面未加载或结构无法核实，不能判为零公告")
var dateRx = regexp.MustCompile(`20\d{2}[-./年]\d{1,2}[-./月]\d{1,2}`)

type Page struct {
	Items       []core.Notice
	Fingerprint string
	Last        bool
}
type Source interface {
	List(context.Context, int) (Page, error)
	Detail(context.Context, core.Notice) ([]parser.Section, error)
}
type ESPIC struct {
	S          core.Settings
	Start, End time.Time
	browser    context.Context
	cancel     func()
	last       time.Time
}

func New(ctx context.Context, s core.Settings, start, end time.Time) (*ESPIC, error) {
	endpoint := os.Getenv("BROWSER_URL")
	if endpoint == "" {
		return nil, errors.New("未配置浏览器服务")
	}
	ac, stop := chromedp.NewRemoteAllocator(ctx, endpoint)
	b, closeTab := chromedp.NewContext(ac)
	// 首次 Run 会分配会话，不能使用渲染单页时的短生命周期上下文。
	timer := time.AfterFunc(time.Duration(s.Timeout)*time.Second, stop)
	err := chromedp.Run(b)
	if !timer.Stop() || err != nil {
		stop()
		closeTab()
		return nil, errors.New("浏览器服务未就绪，请检查 live 配置")
	}
	return &ESPIC{S: s, Start: start, End: end, browser: b, cancel: func() { closeTab(); stop() }}, nil
}
func (e *ESPIC) Close() { e.cancel() }
func (e *ESPIC) pace(ctx context.Context) error {
	wait := time.Until(e.last.Add(time.Duration(e.S.Interval) * time.Millisecond))
	if wait > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	e.last = time.Now()
	return nil
}
func classify(text string) error {
	for _, k := range []string{"列入黑名单", "无法访问该站点", "拒绝访问", "防护节点网关拦截", "Access Denied", "403 Forbidden"} {
		if strings.Contains(text, k) {
			return ErrDenied
		}
	}
	for _, k := range []string{"人机识别", "输入计算结果", "完成验证", "安全验证", "请输入验证码", "WEB 应用防火墙"} {
		if strings.Contains(text, k) {
			return ErrVerify
		}
	}
	return nil
}

// 仅允许解析 ESPIC 公开页面上实际出现的 HTTPS 链接，禁止带凭据的链接及跨站跳转。
func resolve(base, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") {
		return ""
	}
	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	u, err := b.Parse(href)
	if err != nil || u.Scheme != "https" || u.Host != "ebid.espic.com.cn" || u.User != nil {
		return ""
	}
	u.Fragment = ""
	return u.String()
}
func (e *ESPIC) render(ctx context.Context, address string, list bool) (string, error) {
	if resolve(core.SourceURL, address) == "" {
		return "", ErrLayout
	}
	if err := e.pace(ctx); err != nil {
		return "", err
	}
	c, cancel := context.WithTimeout(e.browser, time.Duration(e.S.Timeout)*time.Second)
	defer cancel()
	if err := chromedp.Run(c, chromedp.Navigate(address)); err != nil {
		return "", errors.New("浏览器未就绪或页面导航超时")
	}
	for {
		var text, html, loc string
		if err := chromedp.Run(c, chromedp.Location(&loc), chromedp.Evaluate("document.title+' '+(document.body?.innerText||'')", &text)); err != nil {
			return "", ErrLayout
		}
		if err := classify(text); err != nil {
			return "", err
		}
		if resolve(core.SourceURL, loc) == "" {
			return "", ErrLayout
		}
		ready := list && (dateRx.MatchString(text) || strings.Contains(text, "暂无数据")) || !list && (strings.Contains(text, "招标范围") || strings.Contains(text, "附件") || strings.Contains(text, "标段名称") || strings.Contains(text, "采购范围"))
		if ready {
			if err := chromedp.Run(c, chromedp.OuterHTML("html", &html, chromedp.ByQuery)); err != nil {
				return "", ErrLayout
			}
			if !list || strings.Contains(html, "newslist") || strings.Contains(html, "newsList") || strings.Contains(html, "暂无数据") || strings.Contains(html, "bulletinList") {
				return html, nil
			}
		}
		select {
		case <-c.Done():
			return "", ErrLayout
		case <-time.After(500 * time.Millisecond):
		}
	}
}
func (e *ESPIC) List(ctx context.Context, index int) (Page, error) {
	address := strings.TrimSuffix(core.SourceURL, "1") + strconv.Itoa(index)
	html, err := e.render(ctx, address, true)
	if err != nil {
		return Page{}, err
	}
	return ParseList(html, e.Start, e.End, index)
}

// 对无日期、无链接、重复翻页等不确定情况保留缺口，不跳过可能相关的记录。
func ParseList(html string, start, end time.Time, index int) (Page, error) {
	d, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return Page{}, err
	}
	d.Find("script,style").Remove()
	if err := classify(d.Text()); err != nil {
		return Page{}, err
	}
	var page Page
	current := strings.TrimSpace(d.Find(".pagination .active,.layui-laypage-curr,.page .current").First().Text())
	if n, e := strconv.Atoi(current); e == nil && n != index {
		return page, ErrLayout
	}
	h := sha256.New()
	count, old := 0, 0
	invalid := false
	d.Find(".newslist li,.newsList li,.bulletinList li,#bulletinList li,.newslist tbody tr").Each(func(i int, row *goquery.Selection) {
		a := row.Find("a").First()
		// 标题中也可能有日期，优先使用发布日字段。
		stamp := dateRx.FindString(row.Find("time,.date,.time,.publish-date").First().Text())
		if stamp == "" {
			dates := dateRx.FindAllString(row.Text(), -1)
			if len(dates) > 0 {
				stamp = dates[len(dates)-1]
			}
		}
		if row.Find("th").Length() > 0 {
			return
		}
		name := strings.TrimSpace(a.AttrOr("title", a.Text()))
		link := resolve(core.SourceURL, a.AttrOr("href", ""))
		stamp = strings.NewReplacer("年", "-", "月", "-", ".", "-", "/", "-").Replace(stamp)
		day, err := time.ParseInLocation("2006-1-2", stamp, core.Beijing)
		if name == "" || err != nil {
			invalid = true
			return
		}
		count++
		fmt.Fprintln(h, link)
		if day.Before(start) {
			old++
			return
		}
		if day.After(end) {
			return
		}
		if link == "" {
			invalid = true
			return
		}
		page.Items = append(page.Items, core.Notice{Title: name, URL: link, Published: day.Format("2006-01-02")})
	})
	if invalid {
		return Page{}, ErrLayout
	}
	disabled := d.Find(".pagination .next.disabled,.layui-laypage-next.layui-disabled,.next[disabled],.next[aria-disabled=true]").Length() > 0
	if count == 0 && !(strings.Contains(d.Find(".newslist,.bulletinList,#bulletinList").Text(), "暂无数据") && strings.Contains(d.Text(), "招标信息")) {
		return Page{}, ErrLayout
	}
	page.Last = count == 0 || old == count || disabled
	page.Fingerprint = fmt.Sprintf("%x", h.Sum(nil))
	return page, nil
}

func (e *ESPIC) Detail(ctx context.Context, n core.Notice) ([]parser.Section, error) {
	if isPDF(n.URL) {
		return e.pdf(ctx, n.URL, "公告 PDF")
	}
	html, err := e.render(ctx, n.URL, false)
	if err != nil {
		return nil, err
	}
	parts, err := parser.HTML(html)
	if err != nil {
		return nil, ErrLayout
	}
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(html))
	seen := map[string]bool{}
	var gap error
	doc.Find("a[href],iframe[src],embed[src],object[data]").EachWithBreak(func(_ int, a *goquery.Selection) bool {
		raw := a.AttrOr("href", a.AttrOr("src", a.AttrOr("data", "")))
		label := strings.TrimSpace(a.Text())
		if !isPDF(raw) && !strings.HasSuffix(strings.ToLower(label), ".pdf") {
			if strings.Contains(label, "分包表") || strings.Contains(label, "采购清单") {
				gap = errors.New("分包或清单附件待人工核对")
			}
			return true
		}
		link := resolve(n.URL, raw)
		if link == "" {
			gap = errors.New("关键附件没有可核对的原站链接")
			return true
		}
		if seen[link] {
			return true
		}
		seen[link] = true
		if len(seen) > 12 {
			gap = errors.New("附件过多，余下附件需人工核对")
			return false
		}
		p, err := e.pdf(ctx, link, fmt.Sprintf("附件 %d", len(seen)))
		if err != nil {
			gap = err
			return !errors.Is(err, ErrDenied) && !errors.Is(err, ErrVerify)
		}
		parts = append(parts, p...)
		return true
	})
	if len(seen) == 0 && strings.Contains(doc.Text(), "详见附件") {
		gap = errors.New("公告引用附件但未识别到可用链接")
	}
	return parts, gap
}
func isPDF(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, ".pdf") || strings.Contains(s, "openfilebyid")
}
func (e *ESPIC) pdf(ctx context.Context, address, name string) ([]parser.Section, error) {
	if resolve(core.SourceURL, address) == "" {
		return nil, ErrLayout
	}
	if err := e.pace(ctx); err != nil {
		return nil, err
	}
	client := http.Client{Timeout: 120 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || resolve(core.SourceURL, r.URL.String()) == "" {
			return ErrDenied
		}
		return nil
	}}
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	res, err := client.Do(r)
	if err != nil {
		if errors.Is(err, ErrDenied) {
			return nil, ErrDenied
		}
		return nil, errors.New("附件读取失败")
	}
	defer res.Body.Close()
	if res.StatusCode == 403 || res.StatusCode == 429 {
		return nil, ErrDenied
	}
	if res.StatusCode == 401 {
		return nil, ErrVerify
	}
	if res.StatusCode != 200 {
		return nil, errors.New("附件响应异常")
	}
	const max = 24 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || len(data) > max {
		return nil, errors.New("附件读取失败或超过 24 MB")
	}
	if !strings.HasPrefix(string(data[:min(len(data), 5)]), "%PDF-") {
		if err := classify(string(data)); err != nil {
			return nil, err
		}
	}
	return parser.PDF(ctx, data, name)
}
