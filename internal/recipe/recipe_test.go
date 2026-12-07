package recipe_test

import (
	"math"
	"testing"

	"dyeassist/internal/catalog"
	"dyeassist/internal/color"
	"dyeassist/internal/match"
	"dyeassist/internal/recipe"
)

func seedWineProposal() *recipe.Proposal {
	return &recipe.Proposal{Components: []recipe.Component{
		{DyeID: "dye-red-r195", Amount: 1.15},
		{DyeID: "dye-yellow-y145", Amount: 0.22},
		{DyeID: "dye-blue-b222", Amount: 0.55},
	}}
}

func stdBatchSelection() map[string]string {
	return map[string]string{
		"dye-red-r195":    "batch-red-std",
		"dye-yellow-y145": "batch-yellow-std",
		"dye-blue-b222":   "batch-blue-std",
	}
}

// TestCorrectionChainInvariant 验证核心不变量：
// 无论浴比/温度/批号如何折算实际称量，等效用量 w0 正算出的光谱
// 必须与"用标准工况标准批生成的目标色样"一致（折算只改称重量，不改颜色）。
func TestCorrectionChainInvariant(t *testing.T) {
	cat := catalog.Seed()
	wine, ok := cat.Target("t-wine")
	if !ok {
		t.Fatal("缺少 t-wine 种子色样")
	}

	cond := recipe.Conditions{LiquorRatio: 15, TempC: 70, FabricMassKg: 50}
	plan, err := recipe.Plan(seedWineProposal(), cat, cond, stdBatchSelection())
	if err != nil {
		t.Fatalf("Plan 失败: %v", err)
	}

	rmse := color.SpectralRMSE(plan.PredictedReflectance, wine.Reflectance)
	if rmse > 1e-9 {
		t.Fatalf("折算后正算光谱与目标不一致 RMSE=%.3e", rmse)
	}
	if rep := recipe.Evaluate(wine.Reflectance, plan, color.DefaultGateConfig()); !rep.Pass {
		t.Fatalf("精确配方闸口应通过，原因: %v", rep.Reasons)
	}

	// 手工核对红染料在 LR15/T70 的折回：LR15 行 [0.70,0.82,0.85,0.80]，
	// T70 在 60(0.82) 与 80(0.85) 中点 -> U=0.835；标定锚点 LR10/T60 U0=0.88，标准批 s=1。
	red := plan.Items[0]
	etaWant := 0.835 / 0.88
	if math.Abs(red.UptakeFactor-etaWant) > 1e-12 {
		t.Errorf("η = %.6f, want %.6f", red.UptakeFactor, etaWant)
	}
	weighWant := 1.15 / etaWant
	if math.Abs(red.WeighPctOWF-weighWant) > 1e-9 {
		t.Errorf("实际称量 %%owf = %.6f, want %.6f", red.WeighPctOWF, weighWant)
	}
	// 50kg 布：克数 = w%/100 × (50×1000) = w × 500 = w% × 投布kg × 10。
	gramsWant := weighWant * 50 * 10
	if math.Abs(red.WeighGrams-gramsWant) > 1e-6 {
		t.Errorf("克数 = %.3f, want %.3f", red.WeighGrams, gramsWant)
	}
}

// TestBatchStrengthAndTint 验证批号力份折回与光谱 tint 进入正算。
func TestBatchStrengthAndTint(t *testing.T) {
	cat := catalog.Seed()
	wine, _ := cat.Target("t-wine")

	// 红用 0.97 力份进厂批、蓝用带 tint 的 B2410；工况回到标定锚点 LR10/T60（η=1）。
	sel := map[string]string{
		"dye-red-r195":    "batch-red-2411",
		"dye-yellow-y145": "batch-yellow-std",
		"dye-blue-b222":   "batch-blue-2410",
	}
	plan, err := recipe.Plan(seedWineProposal(), cat,
		recipe.Conditions{LiquorRatio: 10, TempC: 60, FabricMassKg: 100}, sel)
	if err != nil {
		t.Fatal(err)
	}
	red := plan.Items[0]
	if math.Abs(red.BatchStrength-0.97) > 1e-9 {
		t.Errorf("红批号力份应为 0.97，得到 %v", red.BatchStrength)
	}
	if math.Abs(red.WeighPctOWF-1.15/0.97) > 1e-9 {
		t.Errorf("力份折回称量错误: %v", red.WeighPctOWF)
	}
	// 蓝 tint 使预测相对无 tint 的酒红目标出现小偏差，但应仍在宽松闸口内。
	rep := recipe.Evaluate(wine.Reflectance, plan, color.GateConfig{
		MaxDeltaE: 1.5, MaxMI: 1.0, Lights: []string{"D65", "TL84", "A"},
	})
	if rep.SpectralRMSE > 0.01 {
		t.Errorf("批号 tint 影响过大 RMSE=%.4f", rep.SpectralRMSE)
	}
}

// TestGateBlocksWrongRecipe 验证闸口对明显错误配方不放行，并给出原因。
func TestGateBlocksWrongRecipe(t *testing.T) {
	cat := catalog.Seed()
	wine, _ := cat.Target("t-wine")
	empty := &recipe.Proposal{Components: []recipe.Component{
		{DyeID: "dye-red-r195", Amount: 0},
		{DyeID: "dye-yellow-y145", Amount: 0},
		{DyeID: "dye-blue-b222", Amount: 0},
	}}
	plan, err := recipe.Plan(empty, cat, recipe.Conditions{LiquorRatio: 10, TempC: 60}, stdBatchSelection())
	if err != nil {
		t.Fatal(err)
	}
	rep := recipe.Evaluate(wine.Reflectance, plan, color.DefaultGateConfig())
	if rep.Pass {
		t.Fatal("零用量（只有底色）配方不应通过酒红闸口")
	}
	if len(rep.Reasons) == 0 {
		t.Fatal("失败报告必须包含中文原因")
	}
	if len(rep.Lights) != 3 {
		t.Errorf("应核对 3 个光源，得到 %d", len(rep.Lights))
	}
	for _, mi := range rep.Metamerism {
		if mi.Reference != "D65" || (mi.Test != "TL84" && mi.Test != "A") {
			t.Errorf("MI 光源对异常: %s->%s", mi.Reference, mi.Test)
		}
	}
}

// TestMetamerRiskSampleFlagged 验证构造的窄带偏移高风险样在三原色目录下
// 至少有一个光源/MI 超标（同色异谱闸口的核心价值）。
func TestMetamerRiskSampleFlagged(t *testing.T) {
	cat := catalog.Seed()
	risky, ok := cat.Target("t-metamer")
	if !ok {
		t.Fatal("缺少 t-metamer 种子色样")
	}
	coeff := [][]float64{cat.Dyes[0].Coeff, cat.Dyes[1].Coeff, cat.Dyes[2].Coeff}
	w := match.SpectralAmounts(risky.Reflectance, cat.Substrate.Reflectance, coeff)
	prop := &recipe.Proposal{Components: []recipe.Component{
		{DyeID: cat.Dyes[0].ID, Amount: w[0]},
		{DyeID: cat.Dyes[1].ID, Amount: w[1]},
		{DyeID: cat.Dyes[2].ID, Amount: w[2]},
	}}
	plan, err := recipe.Plan(prop, cat, recipe.Conditions{LiquorRatio: 15, TempC: 70}, stdBatchSelection())
	if err != nil {
		t.Fatal(err)
	}
	cfg := color.DefaultGateConfig()
	rep := recipe.Evaluate(risky.Reflectance, plan, cfg)
	if rep.Pass {
		t.Fatalf("高同色异谱风险样不应被三原色配方判为通过；lights=%+v MI=%+v", rep.Lights, rep.Metamerism)
	}
	miFail := false
	for _, mi := range rep.Metamerism {
		if !mi.Pass {
			miFail = true
		}
	}
	if !miFail {
		t.Fatal("高风险样应至少有一个 MI 超标")
	}
}

func TestPlanRejectsUnknownDye(t *testing.T) {
	cat := catalog.Seed()
	bad := &recipe.Proposal{Components: []recipe.Component{{DyeID: "dye-ghost", Amount: 1}}}
	if _, err := recipe.Plan(bad, cat, recipe.Conditions{}, nil); err == nil {
		t.Fatal("未知染料应报错")
	}
}
