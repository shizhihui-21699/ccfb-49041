// Command mockllm 是车间离线环境下的「本地假应答模型服务」。
//
// 它暴露 OpenAI 兼容的 POST /v1/chat/completions：从用户提示中的
// 任务 JSON 块解析出 model.Request，交给确定性 mockgen 脑生成配方，
// 再把配方 JSON 包成 chat completion 返回。
//
// 启动：go run ./cmd/mockllm -addr 127.0.0.1:8099
// 将来替换为真实本地模型时，让 server 的 -model 指向 Ollama/llama.cpp
// 的 OpenAI 兼容地址即可，本服务可退役。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"dyeassist/internal/mockgen"
	"dyeassist/internal/model"
)

type chatRequest struct {
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
	Temperature float64 `json:"temperature"`
}

type chatResponse struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int `json:"index"`
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8099", "监听地址")
	flag.Parse()

	brain := mockgen.New()
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "service": "mockllm", "time": time.Now().Format(time.RFC3339)})
	})
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"object": "list",
			"data":   []map[string]any{{"id": "fake-dye-model", "object": "model", "owned_by": "local-mock"}},
		})
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&req); err != nil {
			writeError(w, 400, "请求解析失败: "+err.Error())
			return
		}
		userContent := ""
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == "user" {
				userContent = req.Messages[i].Content
				break
			}
		}
		mreq, err := extractModelRequest(userContent)
		if err != nil {
			log.Printf("提取任务 JSON 失败: %v", err)
			writeError(w, 400, "无法从提示词中提取任务 JSON: "+err.Error())
			return
		}
		log.Printf("收到配方请求 task=%s color=%s 历史轮次=%d 染料=%d",
			mreq.TaskID, mreq.ColorName, len(mreq.History), len(mreq.Dyes))

		prop, err := brain.Propose(r.Context(), mreq)
		if err != nil {
			writeError(w, 500, "假脑生成失败: "+err.Error())
			return
		}
		propJSON, _ := json.MarshalIndent(prop, "", "  ")
		content := "```json\n" + string(propJSON) + "\n```"

		resp := chatResponse{
			ID:      "chatcmpl-mock-" + fmt.Sprintf("%d", time.Now().UnixNano()),
			Object:  "chat.completion",
			Created: time.Now().Unix(),
			Model:   req.Model,
		}
		resp.Choices = make([]struct {
			Index   int `json:"index"`
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		}, 1)
		resp.Choices[0].Index = 0
		resp.Choices[0].Message.Role = "assistant"
		resp.Choices[0].Message.Content = content
		resp.Choices[0].FinishReason = "stop"
		writeJSON(w, 200, resp)
	})

	srv := &http.Server{Addr: *addr, Handler: logRequests(mux), ReadHeaderTimeout: 30 * time.Second}
	log.Printf("假应答模型服务监听 http://%s （OpenAI 兼容: POST /v1/chat/completions）", *addr)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

// extractModelRequest 从用户提示中取出第一个 ```json 代码块并解析为 model.Request。
func extractModelRequest(content string) (model.Request, error) {
	var block string
	if idx := strings.Index(content, "```json"); idx >= 0 {
		rest := content[idx+len("```json"):]
		if end := strings.Index(rest, "```"); end >= 0 {
			block = rest[:end]
		} else {
			block = rest
		}
	} else {
		start := strings.Index(content, "{")
		end := strings.LastIndex(content, "}")
		if start >= 0 && end > start {
			block = content[start : end+1]
		}
	}
	block = strings.TrimSpace(block)
	if block == "" {
		return model.Request{}, fmt.Errorf("未找到 JSON 块")
	}
	var req model.Request
	if err := json.Unmarshal([]byte(block), &req); err != nil {
		return model.Request{}, fmt.Errorf("任务 JSON 反序列化: %w", err)
	}
	if len(req.Dyes) == 0 || len(req.Target.Reflectance) == 0 {
		return model.Request{}, fmt.Errorf("任务 JSON 缺少 dyes/target")
	}
	return req, nil
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{"message": msg, "type": "mock_error"}})
}
