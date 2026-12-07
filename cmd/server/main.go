// Command server 是染方助手的本地 HTTP 服务：提供 REST API 与内嵌网页操作台。
//
// 典型用法（仓库根目录）：
//
//	go run ./cmd/genseed                         # 首次：生成 data/seed.json
//	go run ./cmd/mockllm                         # 终端 A：本地假模型 :8099
//	go run ./cmd/server -model http://127.0.0.1:8099   # 终端 B：助手 :8080
//
// 不想单独起假模型时可用进程内假脑：
//
//	go run ./cmd/server -model inprocess
//
// 接入车间本地真实模型（Ollama 示例）：
//
//	go run ./cmd/server -model http://127.0.0.1:11434/v1 -model-name qwen2.5:7b
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"dyeassist/internal/api"
	"dyeassist/internal/app"
	"dyeassist/internal/catalog"
	"dyeassist/internal/mockgen"
	"dyeassist/internal/model"
	"dyeassist/internal/session"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP 监听地址")
	dataPath := flag.String("data", "data/seed.json", "染料目录 JSON 路径（不存在则用内置种子）")
	storePath := flag.String("store", "var/sessions.json", "会话持久化 JSON 路径（留空=仅内存）")
	modelEndpoint := flag.String("model", "http://127.0.0.1:8099", "模型地址：http(s)://host:port[/v1]，或 inprocess 用进程内假脑")
	modelName := flag.String("model-name", "fake-dye-model", "模型名（发给 OpenAI 兼容服务的 model 字段）")
	flag.Parse()

	cat, err := catalog.Load(*dataPath)
	if err != nil {
		if os.IsNotExist(err) {
			log.Printf("未找到 %s，使用内置确定性种子目录（可用 `go run ./cmd/genseed` 导出后校准）", *dataPath)
			cat = catalog.Seed()
		} else {
			log.Fatalf("加载染料目录失败: %v", err)
		}
	}
	log.Printf("染料目录已加载：%s，%d 种染料，%d 个色样", cat.Version, len(cat.Dyes), len(cat.Targets))

	store, err := session.NewStore(*storePath)
	if err != nil {
		log.Fatalf("打开会话存储失败: %v", err)
	}

	var proposer model.Proposer
	mode := "http"
	if *modelEndpoint == "inprocess" {
		mode = "inprocess"
		proposer = mockgen.New()
		log.Printf("模型层：进程内假脑 mockgen（无需启动 mockllm）")
	} else {
		proposer = model.NewHTTPClient(*modelEndpoint, *modelName)
		log.Printf("模型层：OpenAI 兼容 HTTP 服务 %s（model=%s）", *modelEndpoint, *modelName)
	}

	svc := app.New(cat, store, proposer)
	srv := api.New(svc, mode, *modelEndpoint)

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 30 * time.Second,
		// 模型首轮/复样可能较慢，不设整体 WriteTimeout，由模型客户端自己控制超时。
	}
	log.Printf("染方助手操作台：http://%s （Ctrl+C 退出）", *addr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
