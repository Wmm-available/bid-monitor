package adapter

import (
	"context"
	"fmt"
	"github.com/Wmm-available/bid-monitor/internal/core"
	"github.com/Wmm-available/bid-monitor/internal/parser"
	"time"
)

// Demo 走真实分页、结构提取和持久化，数据完全合成，不请求站点或模型。
type Demo struct{ End time.Time }

func (d Demo) List(ctx context.Context, index int) (Page, error) {
	day := d.End.In(core.Beijing).Format("2006-01-02")
	titles := []string{"示例能源集团第六批集中招标", "示例电站配套工程采购"}
	return Page{Items: []core.Notice{{Title: titles[index-1], URL: fmt.Sprintf("demo://notice/%d", index), Published: day}}, Fingerprint: fmt.Sprintf("demo-%d", index), Last: index == 2}, nil
}
func (d Demo) Detail(ctx context.Context, n core.Notice) ([]parser.Section, error) {
	if n.URL == "demo://notice/1" {
		return parser.HTML(`<table><tr><th>分标名称</th><th>包号</th><th>标段名称</th><th>采购范围</th><th>投标人资格</th></tr>
 <tr><td rowspan="3">电气设备</td><td>01</td><td>电网调峰系统建设</td><td>采购 50 MW 储能系统及配套控制柜</td><td>设备安装业绩</td></tr>
 <tr><td>02</td><td>站区绿化</td><td>绿化养护及草坪修剪</td><td>有储能电站服务业绩</td></tr>
 <tr><td>03</td><td>BESS 控制器升级</td><td>电池管理系统调试</td><td>无</td></tr></table>`)
	}
	return []parser.Section{parser.Text("标段编号：01\n标段名称：电化学储能站工程设计\n招标范围：初步设计及技术服务\n资格要求：工程设计资质", "示例附件 第 2 页")}, nil
}
