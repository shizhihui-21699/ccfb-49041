package model

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseProposal(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr bool
		amount  float64
	}{
		{
			name: "fenced json",
			content: "好的，配方如下：\n```json\n" +
				`{"components":[{"dye_id":"dye-red-r195","amount":0.5}],"rationale":"ok"}` +
				"\n```",
			amount: 0.5,
		},
		{
			name:    "bare json",
			content: `{"components":[{"dye_id":"dye-blue-b222","amount":1.25}],"changes":[]}`,
			amount:  1.25,
		},
		{name: "no json", content: "我无法给出配方", wantErr: true},
		{name: "empty components", content: `{"components":[]}`, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := ParseProposal(c.content)
			if c.wantErr {
				if err == nil {
					t.Fatal("期望解析错误，得到 nil")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Components) != 1 || p.Components[0].Amount != c.amount {
				t.Fatalf("解析结果异常: %+v", p.Components)
			}
		})
	}
}

func TestChatCompletionsURL(t *testing.T) {
	if got := chatCompletionsURL("http://127.0.0.1:8099"); got != "http://127.0.0.1:8099/v1/chat/completions" {
		t.Errorf("假服务基址拼接错误: %s", got)
	}
	if got := chatCompletionsURL("http://127.0.0.1:11434/v1/"); got != "http://127.0.0.1:11434/v1/chat/completions" {
		t.Errorf("带 /v1 基址拼接错误: %s", got)
	}
}

// TestHTTPClientAgainstFakeServer 验证客户端与 OpenAI 兼容服务的完整协议。
func TestHTTPClientAgainstFakeServer(t *testing.T) {
	var gotBody chatCompletionRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		resp := map[string]any{
			"id": "x", "object": "chat.completion",
			"choices": []map[string]any{{
				"index": 0,
				"message": map[string]string{
					"role": "assistant",
					"content": "```json\n" +
						`{"components":[{"dye_id":"dye-red-r195","amount":0.42}],"rationale":"test"}` +
						"\n```",
				},
				"finish_reason": "stop",
			}},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := NewHTTPClient(srv.URL, "unit-model")
	p, err := c.Propose(context.Background(), Request{ColorName: "单元测试色"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Model != "unit-model" || len(p.Components) != 1 || p.Components[0].Amount != 0.42 {
		t.Fatalf("客户端解析异常: %+v", p)
	}
	if gotBody.Model != "unit-model" || len(gotBody.Messages) != 2 {
		t.Fatalf("请求体异常: model=%s messages=%d", gotBody.Model, len(gotBody.Messages))
	}
	if !strings.Contains(gotBody.Messages[1].Content, "单元测试色") {
		t.Error("用户提示应包含任务数据")
	}
}

func TestHTTPClientServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()
	c := NewHTTPClient(srv.URL, "m")
	if _, err := c.Propose(context.Background(), Request{}); err == nil ||
		!strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("应返回含状态码的错误，得到 %v", err)
	}
}

func TestRenderUserPromptContainsHistory(t *testing.T) {
	req := Request{
		ColorName: "复样色",
		History: []HistoryRound{{
			Index: 1, Trigger: "initial",
			ProposalAmounts: map[string]float64{"dye-red-r195": 1.0},
			LightDeltaE:     map[string]float64{"D65": 3.2},
			GatePass:        false,
		}},
	}
	p := RenderUserPrompt(req)
	if !strings.Contains(p, "复样历史摘要") || !strings.Contains(p, "dye-red-r195=1.000") ||
		!strings.Contains(p, "D65=3.20") {
		t.Fatal("历史摘要未正确渲染")
	}
}
