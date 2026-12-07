.PHONY: help fmt vet test build seed demo mock server clean

# 染方助手 Makefile —— 全部只依赖 Go 标准库，离线可构建。
GO ?= go

help: ## 显示可用目标
	@grep -E '^[a-zA-Z_-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

fmt: ## gofmt 全部代码
	$(GO) fmt ./...

vet: ## go vet 静态检查
	$(GO) vet ./...

test: ## 运行全部单元/集成测试
	$(GO) test -count=1 ./...

build: ## 编译全部入口到 bin/
	mkdir -p bin
	$(GO) build -o bin/dyeassist-server ./cmd/server
	$(GO) build -o bin/dyeassist-mockllm ./cmd/mockllm
	$(GO) build -o bin/dyeassist-demo ./cmd/demo
	$(GO) build -o bin/genseed ./cmd/genseed

seed: ## 导出内置种子目录到 data/seed.json
	$(GO) run ./cmd/genseed -out data/seed.json

demo: ## 跑端到端演示（进程内假脑，无需起服务）
	$(GO) run ./cmd/demo

mock: ## 启动本地假应答模型服务 :8099
	$(GO) run ./cmd/mockllm -addr 127.0.0.1:8099

server: seed ## 启动配方助手 HTTP 服务 :8080（默认对接 :8099 假模型）
	$(GO) run ./cmd/server -addr :8080 -data data/seed.json -store var/sessions.json -model http://127.0.0.1:8099

server-inproc: ## 启动助手但用进程内假脑（无需另起 mock）
	$(GO) run ./cmd/server -addr :8080 -data data/seed.json -store var/sessions.json -model inprocess

# 一键联调：先在一个终端 make mock，再在另一个终端 make server。
clean: ## 清理构建产物与运行时数据
	rm -rf bin var
