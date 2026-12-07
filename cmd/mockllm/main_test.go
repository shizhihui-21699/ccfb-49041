package main

import (
	"testing"

	"dyeassist/internal/model"
)

// TestExtractModelRequestRoundTrip 验证 mockllm 能从 RenderUserPrompt
// 产出的提示词中取回结构化任务（HTTP 集成的关键解析点）。
func TestExtractModelRequestRoundTrip(t *testing.T) {
	req := model.Request{
		TaskID:    "S-TEST",
		ColorName: "协议往返色",
		Target: model.ColorData{
			ID:          "t-x",
			Reflectance: make([]float64, 35),
		},
		Substrate: model.ColorData{Reflectance: make([]float64, 35)},
		Dyes: []model.DyeInfo{{
			ID:    "dye-red-r195",
			Name:  "活性红",
			Coeff: make([]float64, 35),
		}},
		History: []model.HistoryRound{{Index: 1, Trigger: "initial"}},
	}
	// 填充非零光谱，避免被校验拒绝。
	for i := range req.Target.Reflectance {
		req.Target.Reflectance[i] = 0.5
		req.Substrate.Reflectance[i] = 0.9
		req.Dyes[0].Coeff[i] = 1.0
	}
	prompt := model.RenderUserPrompt(req)
	got, err := extractModelRequest(prompt)
	if err != nil {
		t.Fatal(err)
	}
	if got.TaskID != "S-TEST" || got.ColorName != "协议往返色" {
		t.Fatalf("解析任务异常: %+v", got)
	}
	if len(got.History) != 1 || len(got.Dyes) != 1 || len(got.Target.Reflectance) != 35 {
		t.Fatal("嵌套数据丢失")
	}
}

func TestExtractModelRequestBad(t *testing.T) {
	if _, err := extractModelRequest("没有任何 JSON 块"); err == nil {
		t.Fatal("无 JSON 时应报错")
	}
}
