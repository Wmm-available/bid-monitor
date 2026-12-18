// Package parser 提取表格和带字段标签的公告，不跨标段拼接证据。
package parser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/Wmm-available/bid-monitor/internal/core"
)

type Section struct {
	Location, Text string
	Rows           []core.Lot
	Incomplete     bool
}

var spaces = regexp.MustCompile(`\s+`)

func clean(s string) string { return strings.TrimSpace(spaces.ReplaceAllString(s, " ")) }
func has(s string, names ...string) bool {
	for _, name := range names {
		if strings.Contains(s, name) {
			return true
		}
	}
	return false
}
func span(s *goquery.Selection, k string) int {
	v, _ := strconv.Atoi(s.AttrOr(k, "1"))
	if v > 0 && v <= 200 {
		return v
	}
	return 1
}

type cell struct {
	value string
	left  int
}

// 把分标、标段合并单元格的值传给后续行，保留原始包号及前导零。
func table(t *goquery.Selection, where string) Section {
	part := Section{Location: where}
	columns := map[int]cell{}
	var head []string
	var text strings.Builder
	t.Find("tr").Each(func(i int, tr *goquery.Selection) {
		row := map[int]string{}
		for k, c := range columns {
			row[k] = c.value
			c.left--
			if c.left == 0 {
				delete(columns, k)
			} else {
				columns[k] = c
			}
		}
		col := 0
		tr.ChildrenFiltered("th,td").Each(func(_ int, td *goquery.Selection) {
			value := clean(td.Text())
			for n := 0; n < span(td, "colspan"); n++ {
				for {
					if _, ok := row[col]; !ok {
						break
					}
					col++
				}
				row[col] = value
				if size := span(td, "rowspan"); size > 1 {
					columns[col] = cell{value, size - 1}
				}
				col++
			}
		})
		fields := make([]string, len(row))
		for k := range fields {
			fields[k] = row[k]
		}
		joined := strings.Join(fields, " | ")
		text.WriteString(joined + "\n")
		if has(core.Compact(joined), "标段名称", "标包名称", "采购包名称", "标的名称", "分包名称", "项目名称") && len(fields) > 1 {
			head = fields
			return
		}
		if len(head) == 0 || clean(joined) == "" {
			return
		}
		var l core.Lot
		var parent, no, sub, primary string
		for k, h := range head {
			v := row[k]
			h = core.Compact(h)
			switch {
			case has(h, "资格", "业绩", "资质", "要求投标人"):
				continue
			case has(h, "分标编号", "标的编号", "分标名称", "标的名称"):
				parent = v
			case has(h, "标段编号", "标段序号", "标段号"):
				no = v
			case has(h, "包号", "包编号", "包序号", "包件号"):
				sub = v
			case has(h, "包名称", "包件名称"):
				l.Title = v
			case has(h, "标段名称", "项目名称"):
				primary = v
			case has(h, "范围", "采购内容", "招标内容", "采购需求", "技术需求", "主要内容"):
				l.Scope = v
			}
		}
		if l.Title == "" {
			l.Title = primary
		} else if primary != "" && no == "" {
			no = primary
		}
		if l.Title == "" {
			l.Title = parent
			parent = ""
		}
		for _, v := range []string{parent, no, sub} {
			if v != "" {
				if l.No != "" {
					l.No += " / "
				}
				l.No += v
			}
		}
		l.Location = fmt.Sprintf("%s 第 %d 行", where, i+1)
		if l.Title == "" || len(fields) != len(head) {
			part.Incomplete = true
			return
		}
		part.Rows = append(part.Rows, l)
	})
	part.Text = text.String()
	return part
}

func HTML(html string) ([]Section, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, err
	}
	doc.Find("script,style,nav,footer,noscript").Remove()
	var parts []Section
	doc.Find("table").Each(func(i int, t *goquery.Selection) {
		if t.Find("table").Length() > 0 {
			return
		}
		p := table(t, fmt.Sprintf("正文表 %d", i+1))
		if len(p.Rows) > 0 || has(p.Text, "标段", "标包", "招标范围", "采购需求") {
			parts = append(parts, p)
		}
	})
	doc.Find("table").Remove()
	doc.Find("p,br,div,li,h1,h2,h3").Each(func(_ int, n *goquery.Selection) { n.AfterHtml("\n") })
	body := strings.TrimSpace(doc.Find("body").Text())
	if body != "" && (len(parts) == 0 || has(body, "标段名称", "标包名称")) {
		parts = append(parts, Text(body, "公告正文"))
	}
	return parts, nil
}

var field = regexp.MustCompile(`^(?:[一二三四五六七八九十0-9.、（）()]+\s*)?(标段编号|包号|标包编号|标段名称|标包名称|采购范围|招标范围|采购内容|资格要求|投标人资格要求|业绩要求|工期|投标截止时间|项目概况)\s*[:：]\s*(.*)$`)
var splitColumns = regexp.MustCompile(`(?:[ \t]{2,}|\t|[ ]*\|[ ]*)`)

// 处理 pdftotext -layout 保留的对齐表格。列数不一致时保留整页原文交给复核，避免猜测对应关系。
func layout(text, location string) (Section, bool) {
	var body strings.Builder
	columns := 0
	incomplete := false
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		fields := splitColumns.Split(line, -1)
		isHead := has(line, "标段名称", "标包名称", "标的名称") && has(line, "招标范围", "采购范围", "采购内容") && len(fields) >= 2
		if isHead {
			columns = len(fields)
		}
		if columns == 0 {
			continue
		}
		if !isHead && has(line, "投标人资格要求", "资格审查方式", "招标文件的获取") {
			break
		}
		if len(fields) != columns {
			incomplete = true
			continue
		}
		body.WriteString("<tr>")
		for _, s := range fields {
			body.WriteString("<td>" + html.EscapeString(s) + "</td>")
		}
		body.WriteString("</tr>")
	}
	if columns == 0 {
		return Section{}, false
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader("<table>" + body.String() + "</table>"))
	if err != nil {
		return Section{}, false
	}
	p := table(doc.Find("table"), location+" 分包表")
	p.Text = text
	p.Incomplete = p.Incomplete || incomplete
	return p, true
}

// 只接受明确字段边界。未识别的复杂排版留给模型或人工，不能把整份文件归到一个包。
func Text(text, location string) Section {
	if p, ok := layout(text, location); ok {
		return p
	}
	p := Section{Location: location, Text: text}
	l := core.Lot{Location: location}
	continuation := false
	flush := func() {
		if l.Title != "" {
			p.Rows = append(p.Rows, l)
		} else if l.No != "" {
			p.Incomplete = true
		}
		l = core.Lot{Location: location}
	}
	for i, row := range strings.Split(text, "\n") {
		f := field.FindStringSubmatch(clean(row))
		if f == nil {
			// PDF 常在“储”和“能”之间断行。出现下一节或资格标题时立刻停止拼接。
			if continuation {
				next := clean(row)
				if next == "" || has(next, "资格", "业绩", "投标人", "条件", "：", ":", "招标文件") {
					continuation = false
				} else {
					l.Scope += next
				}
			}
			continue
		}
		continuation = false
		switch f[1] {
		case "标段编号", "包号", "标包编号":
			if l.Title != "" {
				flush()
			}
			l.No = f[2]
		case "标段名称", "标包名称":
			if l.Title != "" {
				flush()
			}
			l.Title = f[2]
			l.Location = fmt.Sprintf("%s 行 %d", location, i+1)
		case "招标范围", "采购范围", "采购内容":
			if l.Title != "" {
				l.Scope = f[2]
				continuation = true
			}
		}
	}
	flush()
	return p
}

// Poppler 子进程使用标准输入，避免用来源文件名创建或覆盖主机文件。
func PDF(ctx context.Context, data []byte, name string) ([]Section, error) {
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return nil, errors.New("附件不是有效的 PDF")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-enc", "UTF-8", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	raw, err := cmd.Output()
	if err != nil {
		return nil, errors.New("PDF 无法提取文本")
	}
	var out []Section
	for i, page := range strings.Split(string(raw), "\f") {
		if strings.TrimSpace(page) == "" {
			continue
		}
		out = append(out, Text(page, fmt.Sprintf("%s 第 %d 页", name, i+1)))
	}
	if len(out) == 0 {
		return nil, errors.New("扫描件没有文本层，需 OCR 或人工复核")
	}
	return out, nil
}
