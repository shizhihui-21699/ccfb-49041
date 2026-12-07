// Package recipe 把模型给出的"标准工况等效配方"变成车间可执行的称量单，
// 并运行多光源同色异谱闸口。
//
// 折算链（详见 README「用量折算模型」）：
//
//	模型量 w0（标准批、标定浴比/温度下的等效 %owf）
//	  -- 上染率曲线 η(LR,T)=U(LR,T)/U(LR0,T0) 折回
//	  -- 批号力份 s 折回
//	实际称量 w = w0 / (η · s)
//	预测 K/S = KS底 + Σ w · a_i(λ) · η · s · tint_batch(λ)
//	          = KS底 + Σ w0 · a_i(λ) · tint_batch(λ)
//
// 即：浴比/温度与批号力份只影响"称多少"，批号光谱色相偏差进入配色系数。
package recipe

import (
	"errors"
	"fmt"
	"math"

	"dyeassist/internal/catalog"
	"dyeassist/internal/color"
)

// ErrEmptyProposal 模型未返回任何组分。
var ErrEmptyProposal = errors.New("配方提案为空")

// Conditions 是本次打样的工艺条件。
type Conditions struct {
	LiquorRatio  float64 `json:"liquor_ratio"`   // 浴比，如 10 表示 1:10
	TempC        float64 `json:"temp_c"`         // 染色温度 ℃
	FabricMassKg float64 `json:"fabric_mass_kg"` // 本次投布质量 kg（用于把 %owf 换成克数）
}

// Normalize 补默认值。
func (c Conditions) Normalize() Conditions {
	if c.LiquorRatio <= 0 {
		c.LiquorRatio = 10
	}
	if c.TempC <= 0 {
		c.TempC = 60
	}
	if c.FabricMassKg <= 0 {
		c.FabricMassKg = 100
	}
	return c
}

// Change 描述相对上一轮改了什么（复样上下文的核心记录）。
type Change struct {
	DyeID  string `json:"dye_id"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// Component 是模型返回的一个染料组分。Amount 为标准工况等效用量（%owf）。
type Component struct {
	DyeID  string  `json:"dye_id"`
	Amount float64 `json:"amount"`
	Note   string  `json:"note,omitempty"`
}

// Proposal 是模型的原始配方应答（审计保留）。
type Proposal struct {
	Components []Component `json:"components"`
	Rationale  string      `json:"rationale"`
	Changes    []Change    `json:"changes,omitempty"`
	Model      string      `json:"model,omitempty"`
}

// Item 是称量单上的一行（一种染料 + 选定批号 + 折算过程）。
type Item struct {
	DyeID         string  `json:"dye_id"`
	DyeName       string  `json:"dye_name"`
	Primary       string  `json:"primary"`
	BatchID       string  `json:"batch_id"`
	BatchLabel    string  `json:"batch_label"`
	RefAmount     float64 `json:"ref_amount_pct_owf"` // w0 模型等效量
	UptakeAt      float64 `json:"uptake_at"`          // 本工况实测插值上染率
	UptakeRef     float64 `json:"uptake_ref"`         // 标定工况上染率
	UptakeFactor  float64 `json:"uptake_factor"`      // η
	BatchStrength float64 `json:"batch_strength"`     // s
	WeighPctOWF   float64 `json:"weigh_pct_owf"`      // w 实际称量 %owf
	WeighGrams    float64 `json:"weigh_grams"`        // 按投布量换算的克数
	Note          string  `json:"note,omitempty"`
}

// ForwardModel 是 K/S 线性正算模型：KS = SubKS + Σ w_i Coeff[i]。
// Coeff[i] 已乘选定批号的光谱 tint，因此入参 w 是"等效基准用量 w0"。
type ForwardModel struct {
	Coeff [][]float64 `json:"coeff"`
	SubKS []float64   `json:"substrate_ks"`
}

// PredictRef 用等效用量 w0 正算反射率光谱。
func (f ForwardModel) PredictRef(w []float64) []float64 {
	ks := append([]float64(nil), f.SubKS...)
	for i, wi := range w {
		if i >= len(f.Coeff) {
			break
		}
		for j := range ks {
			ks[j] += wi * f.Coeff[i][j]
		}
	}
	return color.RSpectrum(ks)
}

// PlannedRecipe 是 Go 内核折算后的可执行配方 + 预测光谱。
type PlannedRecipe struct {
	Items                []Item       `json:"items"`
	Conditions           Conditions   `json:"conditions"`
	FabricMassKg         float64      `json:"fabric_mass_kg"`
	TotalWeighPctOWF     float64      `json:"total_weigh_pct_owf"`
	PredictedReflectance []float64    `json:"predicted_reflectance"`
	RefAmounts           []float64    `json:"ref_amounts"`
	Forward              ForwardModel `json:"forward"`
}

// Plan 把模型提案折算成车间称量单并正算预测光谱。
// batchSel: dyeID -> batchID；缺省用染料标准批。
func Plan(p *Proposal, cat *catalog.Catalog, cond Conditions, batchSel map[string]string) (*PlannedRecipe, error) {
	if p == nil || len(p.Components) == 0 {
		return nil, ErrEmptyProposal
	}
	cond = cond.Normalize()

	pr := &PlannedRecipe{
		Conditions:   cond,
		FabricMassKg: cond.FabricMassKg,
		Forward: ForwardModel{
			SubKS: color.KSpectrum(cat.Substrate.Reflectance),
		},
	}

	refAmounts := make([]float64, 0, len(p.Components))
	for _, comp := range p.Components {
		d, ok := cat.Dye(comp.DyeID)
		if !ok {
			return nil, fmt.Errorf("模型给了目录中不存在的染料 %q", comp.DyeID)
		}
		if math.IsNaN(comp.Amount) || comp.Amount < 0 {
			return nil, fmt.Errorf("染料 %s 用量非法: %v", d.ID, comp.Amount)
		}

		batchID := batchSel[d.ID]
		var batch catalog.Batch
		if batchID != "" {
			if b, ok := d.Batch(batchID); ok {
				batch = *b
			} else {
				return nil, fmt.Errorf("染料 %s 不存在批号 %q", d.ID, batchID)
			}
		} else {
			batch = d.RefBatch()
		}

		uAt := d.Uptake.Uptake(cond.LiquorRatio, cond.TempC)
		uRef := d.Uptake.RefUptake()
		eta := 1.0
		if uRef > 1e-9 {
			eta = uAt / uRef
		}
		strength := batch.Strength
		if strength <= 0 {
			strength = 1
		}

		// 折回实际称量用量。
		weighPct := comp.Amount / (eta * strength)
		weighGrams := weighPct / 100.0 * (cond.FabricMassKg * 1000.0)

		coeffAdj := make([]float64, color.NWL)
		for j := 0; j < color.NWL; j++ {
			coeffAdj[j] = d.Coeff[j] * batch.TintAt(j)
		}
		pr.Forward.Coeff = append(pr.Forward.Coeff, coeffAdj)
		refAmounts = append(refAmounts, comp.Amount)
		pr.TotalWeighPctOWF += weighPct

		note := comp.Note
		if math.Abs(batch.Strength-1) > 1e-6 {
			note = appendNote(note, fmt.Sprintf("批号力份 %.2f，称量已除以力份", batch.Strength))
		}
		if math.Abs(eta-1) > 1e-6 {
			note = appendNote(note, fmt.Sprintf("工况上染率 %.1f%%（标定 %.1f%%），η=%.3f", uAt*100, uRef*100, eta))
		}

		pr.Items = append(pr.Items, Item{
			DyeID:         d.ID,
			DyeName:       d.Name,
			Primary:       d.Primary,
			BatchID:       batch.ID,
			BatchLabel:    batch.Label,
			RefAmount:     comp.Amount,
			UptakeAt:      uAt,
			UptakeRef:     uRef,
			UptakeFactor:  eta,
			BatchStrength: strength,
			WeighPctOWF:   weighPct,
			WeighGrams:    weighGrams,
			Note:          note,
		})
	}

	pr.RefAmounts = refAmounts
	pr.PredictedReflectance = pr.Forward.PredictRef(refAmounts)
	return pr, nil
}

func appendNote(a, b string) string {
	if a == "" {
		return b
	}
	return a + "；" + b
}
