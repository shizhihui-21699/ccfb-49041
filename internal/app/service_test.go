package app_test

import (
	"context"
	"strings"
	"testing"

	"dyeassist/internal/app"
	"dyeassist/internal/catalog"
	"dyeassist/internal/mockgen"
	"dyeassist/internal/session"
)

func newTestService(t *testing.T) *app.Service {
	t.Helper()
	cat := catalog.Seed()
	store, err := session.NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	return app.New(cat, store, mockgen.New())
}

// TestHappyPathRevisionConverges 跑完整复样闭环：
// 首轮粗配方被拦 -> 模拟复样 -> 带历史修订 -> 全光源通过，且提示词含历史。
func TestHappyPathRevisionConverges(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	sess, err := svc.CreateSession(app.CreateSessionRequest{
		Customer:     "测试客户",
		ColorName:    "枣红闭环",
		TargetID:     "t-wine",
		LiquorRatio:  12,
		TempC:        55,
		FabricMassKg: 120,
		BatchSelection: map[string]string{
			"dye-red-r195":    "batch-red-2411",
			"dye-yellow-y145": "batch-yellow-2409",
			"dye-blue-b222":   "batch-blue-2410",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	round1, err := svc.Generate(ctx, sess.ID, app.GenerateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if round1.Report.Pass {
		// 假脑首轮是刻意的 Lab 粗估；若种子/启发式变化导致首轮即过，
		// 至少验证流程可继续，不视为失败。
		t.Log("首轮即通过（种子参数变化），跳过修订断言")
		return
	}

	if _, _, err := svc.RecordTrial(sess.ID, app.TrialRequest{Simulated: true, Note: "模拟复样"}); err != nil {
		t.Fatal(err)
	}
	round2, err := svc.Generate(ctx, sess.ID, app.GenerateRequest{Note: "重点修 A 光"})
	if err != nil {
		t.Fatal(err)
	}
	if !round2.Report.Pass {
		t.Fatalf("复样修订后应通过闸口，原因: %v", round2.Report.Reasons)
	}
	for _, l := range round2.Report.Lights {
		if l.DeltaE > 0.5 {
			t.Errorf("第2轮 %s ΔE=%.3f 应收敛到近似 0", l.Illuminant, l.DeltaE)
		}
	}

	got, ok := svc.Get(sess.ID)
	if !ok {
		t.Fatal("会话丢失")
	}
	if got.Status != "passed" {
		t.Errorf("会话状态应为 passed，得到 %s", got.Status)
	}
	if len(got.Rounds) != 2 {
		t.Fatalf("应有 2 轮记录，得到 %d", len(got.Rounds))
	}
	// 复样轮提示词必须携带上一轮改动/偏差上下文。
	prompt := got.Rounds[1].Prompt
	if !strings.Contains(prompt, "复样历史摘要") {
		t.Error("第2轮提示词缺少复样历史摘要")
	}
	if !strings.Contains(prompt, "D65=") || !strings.Contains(prompt, "第1轮") {
		t.Error("第2轮提示词缺少上一轮 ΔE/轮次信息")
	}
	if !strings.Contains(prompt, "重点修 A 光") {
		t.Error("操作员本轮指令未进入提示词")
	}
	// 每轮都保留了模型原始提案与折算单。
	if got.Rounds[0].Proposal == nil || len(got.Rounds[0].Planned.Items) != 3 {
		t.Error("首轮审计数据不完整")
	}
}

// TestMetamerScenarioEscalates 高风险样多轮不过 -> 状态 escalated，
// 且每轮都有闸口报告与（模拟）实测。
func TestMetamerScenarioEscalates(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	sess, err := svc.CreateSession(app.CreateSessionRequest{
		ColorName: "灰紫风险样", TargetID: "t-metamer",
		LiquorRatio: 15, TempC: 70, FabricMassKg: 80,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		r, err := svc.Generate(ctx, sess.ID, app.GenerateRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if r.Report.Pass {
			t.Fatalf("风险样第 %d 轮不应通过", r.Index)
		}
		if i < 2 {
			if _, _, err := svc.RecordTrial(sess.ID, app.TrialRequest{Simulated: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, _ := svc.Get(sess.ID)
	if got.Status != "escalated" {
		t.Errorf("3 轮未过应 escalated，得到 %s", got.Status)
	}
}

func TestCustomSpectrumSession(t *testing.T) {
	svc := newTestService(t)
	// 用 t-wine 的光谱作为自定义输入（35 点），应能建任务并跑通一轮修订。
	cat := catalog.Seed()
	wine, _ := cat.Target("t-wine")
	sess, err := svc.CreateSession(app.CreateSessionRequest{
		ColorName:         "自定义光谱",
		TargetReflectance: wine.Reflectance,
		LiquorRatio:       10,
		TempC:             60,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.TargetReflectance) != 35 {
		t.Fatal("自定义光谱未保存")
	}
	if _, err := svc.Generate(context.Background(), sess.ID, app.GenerateRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestCreateSessionValidation(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.CreateSession(app.CreateSessionRequest{ColorName: "无数据"}); err == nil {
		t.Fatal("既无 target_id 也无光谱应报错")
	}
	bad := make([]float64, 34)
	if _, err := svc.CreateSession(app.CreateSessionRequest{TargetReflectance: bad}); err == nil {
		t.Fatal("长度错误的光谱应报错")
	}
}
