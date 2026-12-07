// Command genseed 把内置确定性种子目录导出为 data/seed.json，
// 供车间用本厂实测数据校准后直接编辑、由 server 加载。
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"dyeassist/internal/catalog"
)

func main() {
	out := flag.String("out", "data/seed.json", "输出 JSON 路径")
	flag.Parse()

	c := catalog.Seed()
	if err := c.Validate(); err != nil {
		log.Fatalf("种子目录校验失败: %v", err)
	}
	if dir := filepath.Dir(*out); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatal(err)
		}
	}
	if err := c.Save(*out); err != nil {
		log.Fatalf("写入 %s 失败: %v", *out, err)
	}
	log.Printf("已写出种子目录 %s：%d 种染料、%d 个客户色样、底色 %s",
		*out, len(c.Dyes), len(c.Targets), c.Substrate.ID)
}
