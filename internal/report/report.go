// Package report 从一致性快照生成 Excel 以及仅在进程内测试的邮件。
package report

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"github.com/Wmm-available/bid-monitor/internal/core"
	"github.com/xuri/excelize/v2"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

func mode(r core.Run) string {
	if r.Mode == "demo" {
		return "模拟样本"
	}
	return "ESPIC 原站"
}
func state(r core.Run) string {
	v := map[string]string{"completed": "处理完成", "paused": "已暂停", "running": "运行中", "blocked": "受阻", "queued": "排队中", "partial": "部分完成", "failed": "执行失败", "cancelled": "已取消"}[r.Status]
	if r.Mode == "demo" {
		return v + "（仅演示）"
	}
	if r.Status != "completed" || r.Gaps > 0 {
		return v + "（覆盖不完整）"
	}
	return v + "（待独立核对）"
}
func stamp(t time.Time) string { return t.In(core.Beijing).Format("2006-01-02 15:04") }
func Excel(r core.Run, rows []core.Lot) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", "命中明细"); err != nil {
		return nil, err
	}
	for _, s := range []string{"待复核", "采集覆盖"} {
		if _, err := f.NewSheet(s); err != nil {
			return nil, err
		}
	}
	style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"126B64"}}})
	if err != nil {
		return nil, err
	}
	put := func(sheet string, row int, values ...string) error {
		for idx, v := range values {
			cell, _ := excelize.CoordinatesToCellName(idx+1, row)
			// 任何外部文本强制作为字符串，保留 01 等包号并阻止公式执行。
			if e := f.SetCellStr(sheet, cell, v); e != nil {
				return e
			}
			if row == 1 {
				if e := f.SetCellStyle(sheet, cell, cell, style); e != nil {
					return e
				}
			}
		}
		return nil
	}
	for _, sheet := range []string{"命中明细", "待复核"} {
		if err := put(sheet, 1, "来源", "发布日期", "公告原题", "分标及包号", "标段名称", "采购范围", "关键词", "证据", "位置", "判定原因", "原公告链接"); err != nil {
			return nil, err
		}
		for i, width := range []float64{16, 14, 42, 22, 35, 50, 14, 45, 32, 32, 50} {
			col, _ := excelize.ColumnNumberToName(i + 1)
			if err := f.SetColWidth(sheet, col, col, width); err != nil {
				return nil, err
			}
		}
		if e := f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); e != nil {
			return nil, e
		}
	}
	next := map[string]int{"命中明细": 2, "待复核": 2}
	for _, l := range rows {
		sheet := map[string]string{"hit": "命中明细", "review": "待复核"}[l.Status]
		if sheet == "" {
			continue
		}
		number := next[sheet]
		next[sheet]++
		url := l.URL
		if r.Mode == "demo" {
			url = "合成数据，无原站链接"
		}
		if err := put(sheet, number, mode(r), l.Published, l.NoticeTitle, l.No, l.Title, l.Scope, r.Keyword, l.Evidence, l.Location, l.Reason, url); err != nil {
			return nil, err
		}
		if strings.HasPrefix(url, "https://ebid.espic.com.cn/") {
			if err := f.SetCellHyperLink(sheet, fmt.Sprintf("K%d", number), url, "External"); err != nil {
				return nil, err
			}
		}
	}
	for i, p := range [][2]string{{"指标", "本次运行"}, {"批次", fmt.Sprint(r.ID)}, {"来源", mode(r)}, {"覆盖判定", state(r)}, {"北京时间", stamp(r.Start) + " 至 " + stamp(r.End)}, {"已扫描页", fmt.Sprint(r.Page)}, {"发现公告", fmt.Sprint(r.Notices)}, {"完整详情", fmt.Sprint(r.Details)}, {"标段总数", fmt.Sprint(r.Lots)}, {"命中", fmt.Sprint(r.Hits)}, {"待复核", fmt.Sprint(r.Reviews)}, {"采集缺口", fmt.Sprint(r.Gaps)}, {"说明", r.Message}} {
		if e := put("采集覆盖", i+1, p[0], p[1]); e != nil {
			return nil, e
		}
	}
	if err := f.SetColWidth("采集覆盖", "A", "A", 20); err != nil {
		return nil, err
	}
	if err := f.SetColWidth("采集覆盖", "B", "B", 85); err != nil {
		return nil, err
	}
	b, e := f.WriteToBuffer()
	if e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

func Message(r core.Run, book []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	subject := fmt.Sprintf("【模拟投递】%s · %s · 已命中 %d 个标段", mode(r), state(r), r.Hits)
	fmt.Fprintf(&buf, "From: test@localhost\r\nTo: preview@localhost\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%q\r\n\r\n", mime.BEncoding.Encode("utf-8", subject), w.Boundary())
	text, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}})
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(text, "%s 至 %s（北京时间）\r\n%s，公告 %d 份，标段 %d 个，命中 %d 个，待复核 %d 个，缺口 %d 处。\r\n%s", stamp(r.Start), stamp(r.End), state(r), r.Notices, r.Lots, r.Hits, r.Reviews, r.Gaps, r.Message)
	a, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}, "Content-Disposition": {fmt.Sprintf("attachment; filename=bid-monitor-%d.xlsx", r.ID)}, "Content-Transfer-Encoding": {"base64"}})
	if err != nil {
		return nil, err
	}
	enc := base64.StdEncoding.EncodeToString(book)
	for len(enc) > 0 {
		n := min(len(enc), 76)
		fmt.Fprint(a, enc[:n], "\r\n")
		enc = enc[n:]
	}
	if e := w.Close(); e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}

// net.Pipe 在内存中完成 SMTP 握手与 DATA 投递。没有真实地址、端口或网络出口。
func Simulate(msg []byte) error {
	client, server := net.Pipe()
	defer client.Close()
	deadline := time.Now().Add(10 * time.Second)
	client.SetDeadline(deadline)
	server.SetDeadline(deadline)
	go func() {
		defer server.Close()
		r := textproto.NewReader(bufio.NewReader(server))
		fmt.Fprint(server, "220 localhost\r\n")
		for {
			line, e := r.ReadLine()
			if e != nil {
				return
			}
			switch line {
			case "DATA":
				fmt.Fprint(server, "354 message\r\n")
				data, e := io.ReadAll(r.DotReader())
				expected := bytes.ReplaceAll(msg, []byte("\r\n"), []byte("\n"))
				if e != nil || sha256.Sum256(data) != sha256.Sum256(expected) {
					fmt.Fprint(server, "554 invalid data\r\n")
					return
				}
				fmt.Fprint(server, "250 accepted\r\n")
			case "QUIT":
				fmt.Fprint(server, "221 bye\r\n")
				return
			default:
				fmt.Fprint(server, "250 localhost\r\n")
			}
		}
	}()
	c, e := smtp.NewClient(client, "localhost")
	if e != nil {
		return e
	}
	if e = c.Mail("test@localhost"); e != nil {
		return e
	}
	if e = c.Rcpt("preview@localhost"); e != nil {
		return e
	}
	w, e := c.Data()
	if e != nil {
		return e
	}
	if _, e = w.Write(msg); e != nil {
		return e
	}
	if e = w.Close(); e != nil {
		return e
	}
	return c.Quit()
}
