package report

import (
	"bytes"
	"encoding/base64"
	"github.com/Wmm-available/bid-monitor/internal/core"
	"github.com/xuri/excelize/v2"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"testing"
)

func TestWorkbookAndMail(t *testing.T) {
	r := core.Run{ID: 3, Mode: "demo", Status: "completed", Hits: 1, Reviews: 1, Keyword: "储能"}
	data, e := Excel(r, []core.Lot{{Status: "hit", No: "01", Title: "=1+2"}, {Status: "review", Title: "待核对"}, {Status: "miss"}})
	if e != nil {
		t.Fatal(e)
	}
	f, e := excelize.OpenReader(bytes.NewReader(data))
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if f.SheetCount != 3 {
		t.Fatal(f.SheetCount)
	}
	rows, e := f.GetRows("命中明细")
	if e != nil || len(rows) != 2 || rows[1][3] != "01" || rows[1][4] != "=1+2" {
		t.Fatal(e, rows)
	}
	if s, _ := f.GetCellFormula("命中明细", "E2"); s != "" {
		t.Fatal("外部文本成为公式")
	}
	msg, e := Message(r, data)
	if e != nil {
		t.Fatal(e)
	}
	m, e := mail.ReadMessage(bytes.NewReader(msg))
	if e != nil {
		t.Fatal(e)
	}
	_, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	reader := multipart.NewReader(m.Body, params["boundary"])
	reader.NextPart()
	attachment, e := reader.NextPart()
	if e != nil {
		t.Fatal(e)
	}
	body, e := io.ReadAll(base64.NewDecoder(base64.StdEncoding, attachment))
	if e != nil || !bytes.Equal(data, body) {
		t.Fatal("邮件附件与报表不一致")
	}
	if e = Simulate(msg); e != nil {
		t.Fatal(e)
	}
}
