package llm

import (
	"context"
	"encoding/json"
	"github.com/Wmm-available/bid-monitor/internal/parser"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalProtocol(t *testing.T) {
	// 仅向当前进程的模拟 HTTP 服务发请求。
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/paas/v4/chat/completions" || r.Header.Get("Authorization") != "Bearer fake" {
			t.Errorf("协议地址或认证错误 %s", r.URL.Path)
		}
		var req struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "glm-5.3-flash" {
			t.Error("模型参数错误")
		}
		w.Header().Set("Content-Type", "application/json")
		reply := `{"rows":[{"no":"01","title":"甲站储能改造","scope":"储能设备供货","quote":"标段编号 01 标段名称 甲站储能改造 招标范围 储能设备供货"}]}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": reply}, "finish_reason": "stop"}}})
	}))
	defer mock.Close()
	c, e := connect(mock.URL+"/api/paas/v4", "glm-5.3-flash", "fake")
	if e != nil {
		t.Fatal(e)
	}
	if e = c.Test(context.Background()); e != nil {
		t.Fatal(e)
	}
}
func TestInvalidModelEvidence(t *testing.T) {
	for _, raw := range []string{`bad json`, `{}`, `{"rows":[{"title":"虚构储能项目","quote":"虚构储能项目"}]}`} {
		if _, e := decode(raw, parser.Section{Text: "空调安装"}); e == nil {
			t.Fatal(raw)
		}
	}
}
