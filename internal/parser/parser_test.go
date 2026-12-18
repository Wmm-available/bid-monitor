package parser

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

func TestPDFTable(t *testing.T) {
	p := Text("标段编号   标段名称    招标范围    资格要求\n01   配套工程    储能系统建设    无\n02    站区保洁   保洁服务    储能项目经验", "第 3 页")
	if len(p.Rows) != 2 || p.Incomplete || p.Rows[0].No != "01" || p.Rows[1].Scope != "保洁服务" {
		t.Fatal(p)
	}
}
func TestPDFLineBreak(t *testing.T) {
	p := Text("标段编号：01\n标段名称：系统建设\n招标范围：配套储\n能设备\n资格要求：有储能业绩\n标段编号：02\n标段名称：机房装修\n招标范围：装修工程\n投标人资格要求：储能项目业绩", "测试附件")
	if len(p.Rows) != 2 || p.Rows[0].Scope != "配套储能设备" || p.Rows[1].Scope != "装修工程" {
		t.Fatal(p)
	}
}

// 构造只有一行文本的最小 PDF，确认容器内能真正调用 Poppler，避免依赖真实公告。
func TestPoppler(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("此环境未安装 Poppler，需在容器中执行")
	}
	content := "BT /F1 14 Tf 30 200 Td (BESS DEMO) Tj ET\n"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	xref := "xref\n0 6\n0000000000 65535 f \n"
	for i, obj := range objects {
		xref += fmt.Sprintf("%010d 00000 n \n", b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	fmt.Fprintf(&b, "%strailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref, b.Len())
	pages, err := PDF(context.Background(), []byte(b.String()), "演示 PDF")
	if err != nil || len(pages) != 1 || !strings.Contains(pages[0].Text, "BESS DEMO") {
		t.Fatal(pages, err)
	}
}
