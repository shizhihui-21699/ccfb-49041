// Command demo 以进程内假脑跑通两个端到端场景，无需启动任何服务：
//
//	场景 A（常规色·枣红）：首轮"只看 D65 Lab 的粗配方"被多光源闸口拦下
//	 -> 写入模拟复样实测 -> 复样轮携带历史改用全光谱匹配 -> 全光源通过，
//	 并展示浴比/温度曲线插值与批号力份的用量折回。
//
//	场景 B（高同色异谱风险样·灰紫）：光谱不在本厂三原色能力空间内，
//	 多轮后闸口仍不通过 -> 系统正确升级为"需人工/扩染料"，绝不放行。
//
// 退出码：场景 A 未能收敛到通过时为 1（可用于 CI 冒烟）。
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"dyeassist/internal/app"
	"dyeassist/internal/catalog"
	"dyeassist/internal/mockgen"
	"dyeassist/internal/session"
)

func main() {
	ctx := context.Background()
	cat := catalog.Seed()
	store, err := session.NewStore("") // 纯内存
	if err != nil {
		fatal(err)
	}
	svc := app.New(cat, store, mockgen.New())

	fmt.Println("================================================================")
	fmt.Println(" 染方助手 · 端到端演示（Go 内核 + 本地假应答脑，全离线）")
	fmt.Println("================================================================")

	okA := runHappyPath(ctx, svc)
	runMetamerScenario(ctx, svc)

	fmt.Println("\n================================================================")
	if okA {
		fmt.Println(" 冒烟结论：常规色复样闭环收敛，折算/闸口/历史上下文全部生效 ✅")
		os.Exit(0)
	}
	fmt.Println(" 冒烟结论：常规色场景未在限定轮次内通过 ❌")
	os.Exit(1)
}

// runHappyPath 场景 A：枣红，刻意选插值网格之间的工况 + 全部非标准进厂批。
func runHappyPath(ctx context.Context, svc *app.Service) bool {
	fmt.Println("\n【场景 A】客户样 t-wine 枣红｜工况 浴比1:12、55℃、投布120kg")
	fmt.Println(" 批号：红 R2411(力份0.97)、黄 Y2409(力份1.03)、蓝 B2410(力份0.99+光谱偏差)")
	sess, err := svc.CreateSession(app.CreateSessionRequest{
		Customer:     "恒泰服饰",
		ColorName:    "枣红（针织裤料）",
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
		fatal(err)
	}

	const maxRounds = 4
	for i := 1; i <= maxRounds; i++ {
		note := ""
		if i == 2 {
			note = "上轮 A 光偏差大，请结合实测与改动按全光谱残差修正"
		}
		round, err := svc.Generate(ctx, sess.ID, app.GenerateRequest{Note: note})
		if err != nil {
			fatal(err)
		}
		printRound(round)

		if round.Report.Pass {
			fmt.Println("  >>> 场景 A：第", round.Index, "轮闸口全部通过，称量单可下发打样。")
			printHistoryExcerpt(svc, sess.ID, round.Index)
			return true
		}

		// 模拟车间实物复样：用本轮折算配方的正算光谱作为测色仪读数（数字孪生）。
		if _, trial, err := svc.RecordTrial(sess.ID, app.TrialRequest{
			Simulated: true,
			Note:      "演示：以本轮配方正算光谱作为复样测色值",
		}); err != nil {
			fatal(err)
		} else {
			fmt.Printf("  --- 已写入模拟复样实测，各光源 ΔE00：")
			for _, l := range trial.Lights {
				fmt.Printf("%s=%.2f ", l.Illuminant, l.DeltaE)
			}
			fmt.Println()
		}
	}
	return false
}

// runMetamerScenario 场景 B：超出三原色光谱能力的高风险样，验证拦截与升级。
func runMetamerScenario(ctx context.Context, svc *app.Service) {
	fmt.Println("\n【场景 B】客户样 t-metamer 灰紫（窄带偏移光谱，高同色异谱风险）")
	fmt.Println(" 工况 浴比1:15、70℃、投布80kg；使用目录默认当前进厂批；最多 3 轮")
	sess, err := svc.CreateSession(app.CreateSessionRequest{
		Customer:     "岚庭品牌",
		ColorName:    "灰紫（橱窗展示款）",
		TargetID:     "t-metamer",
		LiquorRatio:  15,
		TempC:        70,
		FabricMassKg: 80,
	})
	if err != nil {
		fatal(err)
	}

	for i := 1; i <= 3; i++ {
		round, err := svc.Generate(ctx, sess.ID, app.GenerateRequest{})
		if err != nil {
			fatal(err)
		}
		printRound(round)
		if round.Report.Pass {
			fmt.Println("  >>> 场景 B：意外通过（种子参数下该样被三原色覆盖）。")
			return
		}
		if i < 3 {
			if _, _, err := svc.RecordTrial(sess.ID, app.TrialRequest{Simulated: true}); err != nil {
				fatal(err)
			}
		}
	}
	sess2, _ := svc.Get(sess.ID)
	fmt.Println("\n  >>> 场景 B 结论：连续 3 轮多光源闸口未通过，任务状态 =", sess2.Status)
	fmt.Println("      系统不允许模型配方直接放行；处置建议：新增一支覆盖缺失波段的染料")
	fmt.Println("      （如紫/品红）、向客户确认可接受光源与 ΔE 放宽、或安排人工小样比对。")
}

func printRound(r *session.Round) {
	fmt.Printf("\n──────── 第 %d 轮（%s）%s ────────\n", r.Index, triggerCN(r.Trigger), r.CreatedAt)
	if r.Proposal != nil {
		fmt.Println(" 模型建议（标准工况等效用量，单位 % owf）：")
		for _, c := range r.Proposal.Components {
			fmt.Printf("   - %-16s w0 = %.3f\n", c.DyeID, c.Amount)
		}
		if len(r.Proposal.Changes) > 0 {
			fmt.Println(" 模型声明改动：")
			for _, c := range r.Proposal.Changes {
				fmt.Printf("   * %s: %s → %s（%s）\n", c.DyeID, c.From, c.To, c.Reason)
			}
		}
	}
	if r.Planned != nil {
		fmt.Println(" 折算称量单：")
		fmt.Printf("   %-16s %-22s %8s %7s %7s %7s %9s %10s\n",
			"染料", "批号", "w0", "上染率", "η", "力份s", "w(%owf)", "克数")
		for _, it := range r.Planned.Items {
			fmt.Printf("   %-16s %-22s %8.3f %6.1f%% %7.3f %7.2f %9.3f %9.1fg\n",
				it.DyeID, truncate(it.BatchLabel, 22), it.RefAmount,
				it.UptakeAt*100, it.UptakeFactor, it.BatchStrength,
				it.WeighPctOWF, it.WeighGrams)
		}
	}
	if r.Report != nil {
		fmt.Println(" 多光源闸口：")
		for _, l := range r.Report.Lights {
			mark := "PASS"
			if !l.Pass {
				mark = "FAIL"
			}
			fmt.Printf("   [%s] %-28s ΔE00=%5.2f 限值%.1f  %s\n",
				l.Illuminant, truncate(l.IlluminantName, 28), l.DeltaE, 1.5, mark)
		}
		for _, mi := range r.Report.Metamerism {
			mark := "PASS"
			if !mi.Pass {
				mark = "FAIL"
			}
			fmt.Printf("   [MI] %s→%s 指数=%5.2f（未修剪ΔE=%.2f，主光残差=%.2f） 限值1.0  %s\n",
				mi.Reference, mi.Test, mi.Index, mi.RawDeltaE, mi.PrimaryTrimResidual, mark)
		}
		fmt.Printf("   光谱 RMSE=%.4f 最大偏差=%.4f@%.0fnm；状态判定：%s\n",
			r.Report.SpectralRMSE, r.Report.SpectralMaxErr, r.Report.MaxErrWavelength,
			map[bool]string{true: "通过", false: "未通过"}[r.Report.Pass])
		for _, reason := range r.Report.Reasons {
			fmt.Println("   ⚠ " + reason)
		}
	}
}

// printHistoryExcerpt 从第二轮保存的提示词中抽出"复样历史摘要"段，证明上下文传递。
func printHistoryExcerpt(svc *app.Service, id string, passedRound int) {
	sess, ok := svc.Get(id)
	if !ok || passedRound < 2 || len(sess.Rounds) < 2 {
		return
	}
	prompt := sess.Rounds[1].Prompt
	start := strings.Index(prompt, "【复样历史摘要")
	if start < 0 {
		return
	}
	end := strings.Index(prompt[start:], "【调色工本轮指令】")
	excerpt := prompt[start:]
	if end > 0 {
		excerpt = prompt[start : start+end]
	}
	fmt.Println("\n  --- 第 2 轮发给模型的「复样历史」上下文节选 ---")
	for _, line := range strings.Split(strings.TrimSpace(excerpt), "\n") {
		fmt.Println("  | " + line)
	}
}

func triggerCN(t string) string {
	if t == "revision" {
		return "复样修订"
	}
	return "首轮初配"
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "演示失败:", err)
	os.Exit(2)
}
