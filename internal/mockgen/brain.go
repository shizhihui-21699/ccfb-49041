// Package mockgen 是"本地假应答服务"的确定性配方生成脑。
//
// 它不是真实大模型，而是一个可复现的物理启发式应答器，用来在车间离线、
// 真实本地模型尚未部署时顶住联调与演示：
//   - 第一轮：只按 D65 下 Lab 做三通道线性反解（模拟"凭颜色数值猜配方"的
//     弱模型），不看全光谱，因此天然可能在 TL84/A 下同色异谱超标；
//   - 复样轮：读取历史，改用 Kubelka-Munk 全光谱 NNLS 重新解算，
//     并生成相对上一轮的 changes。
//
// 真正部署时 cmd/mockllm 换成任何 OpenAI 兼容本地模型即可，
// Go 侧的折算与闸口逻辑完全不变。
package mockgen

import (
	"context"
	"fmt"
	"math"

	"dyeassist/internal/color"
	"dyeassist/internal/match"
	"dyeassist/internal/model"
	"dyeassist/internal/recipe"
)

// Brain 是假模型。
type Brain struct{}

// New 创建假模型脑。
func New() *Brain { return &Brain{} }

// Propose 实现 model.Proposer。
func (b *Brain) Propose(_ context.Context, req model.Request) (recipe.Proposal, error) {
	if len(req.History) == 0 {
		return initialGuess(req), nil
	}
	return reviseWithHistory(req), nil
}

func labOf(cd model.ColorData, id string) color.Lab {
	if l, ok := cd.Lab[id]; ok {
		return color.Lab{L: l.L, A: l.A, B: l.B}
	}
	l, _ := color.SpectrumLab(cd.Reflectance, id)
	return l
}

// initialGuess 模拟只依据主光源 Lab 的粗略配色。
func initialGuess(req model.Request) recipe.Proposal {
	target := labOf(req.Target, "D65")
	sub := labOf(req.Substrate, "D65")
	n := len(req.Dyes)

	amounts := make([]float64, n)
	if n == 3 {
		// 每个染料在单位用量下相对于底色的 Lab 增量，构成 3×3 线性映射。
		M := make([][]float64, 3)
		for r := range M {
			M[r] = make([]float64, 3)
		}
		ksSub := color.KSpectrum(req.Substrate.Reflectance)
		for j, d := range req.Dyes {
			ks := append([]float64(nil), ksSub...)
			for i := range ks {
				if i < len(d.Coeff) {
					ks[i] += d.Coeff[i] // 单位用量 w=1
				}
			}
			l, _ := color.SpectrumLab(color.RSpectrum(ks), "D65")
			M[0][j] = l.L - sub.L
			M[1][j] = l.A - sub.A
			M[2][j] = l.B - sub.B
		}
		rhs := []float64{target.L - sub.L, target.A - sub.A, target.B - sub.B}
		if w := solve3(M, rhs); w != nil {
			amounts = w
		} else {
			amounts = spectralFallback(req)
		}
	} else {
		amounts = spectralFallback(req)
	}

	comps := make([]recipe.Component, 0, n)
	for i, d := range req.Dyes {
		w := math.Max(0, amounts[i])
		// 模拟打样间粗称/模型输出粒度：0.05 %owf 一档。
		w = math.Round(w*20) / 20
		comps = append(comps, recipe.Component{
			DyeID:  d.ID,
			Amount: w,
			Note:   "假模型初配：仅按 D65 Lab 线性估算，未做全光谱同色异谱优化",
		})
	}
	return recipe.Proposal{
		Components: comps,
		Rationale: "本地假应答（初配）：依据客户样 D65 Lab 与面料底色，按红/黄/蓝三原色 Lab 增量线性反解，" +
			"用量按 0.05%owf 取整。该结果尚未经过本厂多光源闸口与上染/批号折算，请以系统核对报告为准。",
		Model: "mock-dye-brain-v1",
	}
}

// reviseWithHistory 模拟拿到复样历史后的光谱修正。
func reviseWithHistory(req model.Request) recipe.Proposal {
	n := len(req.Dyes)
	coeff := make([][]float64, n)
	for i, d := range req.Dyes {
		coeff[i] = d.Coeff
	}
	wStar := match.SpectralAmounts(req.Target.Reflectance, req.Substrate.Reflectance, coeff)

	last := req.History[len(req.History)-1]
	prev := map[string]float64{}
	for k, v := range last.ProposalAmounts {
		prev[k] = v
	}

	comps := make([]recipe.Component, 0, n)
	changes := make([]recipe.Change, 0, n)
	worstLight, worstDE := worstLightDE(last.LightDeltaE)
	for i, d := range req.Dyes {
		w := math.Max(0, wStar[i])
		w = math.Round(w*1000) / 1000 // 0.001 %owf 粒度
		old := prev[d.ID]
		comps = append(comps, recipe.Component{
			DyeID:  d.ID,
			Amount: w,
			Note:   "假模型复样修正：K/S 全光谱 NNLS 解算（含批号光谱系数）",
		})
		if math.Abs(w-old) > 0.0005 {
			reason := fmt.Sprintf("上轮闸口 %s 下 ΔE00=%.2f 未过，按全光谱残差重新分配三原色", worstLight, worstDE)
			if len(last.TrialDeltaE) > 0 {
				if tl, td := worstLightDE(last.TrialDeltaE); td > 0 {
					reason = fmt.Sprintf("复样实测 %s 下 ΔE00=%.2f 暴露光谱偏差，结合上轮改动做残差修正", tl, td)
				}
			}
			changes = append(changes, recipe.Change{
				DyeID:  d.ID,
				From:   fmt.Sprintf("%.3f", old),
				To:     fmt.Sprintf("%.3f", w),
				Reason: reason,
			})
		}
	}

	rationale := "本地假应答（复样修订）：已读取全部历史轮次——上轮建议量、系统按浴比/温度/批号折算的实际称量、" +
		"各光源 ΔE00 与 MI、复样实测光谱及人工改动；本轮在 K/S 空间对 35 个波长做非负最小二乘全光谱匹配，" +
		"使 D65/TL84/A 三光源同时收敛。"
	if req.Instruction != "" {
		rationale += " 调色工指令：" + req.Instruction
	}
	return recipe.Proposal{
		Components: comps,
		Rationale:  rationale,
		Changes:    changes,
		Model:      "mock-dye-brain-v2",
	}
}

func spectralFallback(req model.Request) []float64 {
	coeff := make([][]float64, len(req.Dyes))
	for i, d := range req.Dyes {
		coeff[i] = d.Coeff
	}
	return match.SpectralAmounts(req.Target.Reflectance, req.Substrate.Reflectance, coeff)
}

func worstLightDE(m map[string]float64) (string, float64) {
	bestID, bestV := "D65", 0.0
	for _, id := range color.LightOrder {
		if v, ok := m[id]; ok && v > bestV {
			bestID, bestV = id, v
		}
	}
	return bestID, bestV
}

// solve3 解 3×3 线性方程组 M x = rhs（部分主元高斯消元）；奇异返回 nil。
func solve3(M [][]float64, rhs []float64) []float64 {
	A := make([][]float64, 3)
	for i := range A {
		A[i] = append([]float64(nil), M[i]...)
	}
	y := append([]float64(nil), rhs...)
	for col := 0; col < 3; col++ {
		piv, best := col, math.Abs(A[col][col])
		for r := col + 1; r < 3; r++ {
			if v := math.Abs(A[r][col]); v > best {
				best, piv = v, r
			}
		}
		if best < 1e-10 {
			return nil
		}
		if piv != col {
			A[col], A[piv] = A[piv], A[col]
			y[col], y[piv] = y[piv], y[col]
		}
		for r := col + 1; r < 3; r++ {
			f := A[r][col] / A[col][col]
			A[r][col] = 0
			for c := col + 1; c < 3; c++ {
				A[r][c] -= f * A[col][c]
			}
			y[r] -= f * y[col]
		}
	}
	x := make([]float64, 3)
	for i := 2; i >= 0; i-- {
		s := y[i]
		for c := i + 1; c < 3; c++ {
			s -= A[i][c] * x[c]
		}
		x[i] = s / A[i][i]
	}
	return x
}
