package recipe

import (
	"fmt"
	"math"
	"strings"

	"dyeassist/internal/color"
)

// Metamerism 是一对光源下的同色异谱指数（工程化 CMCC 思路）：
// 先把配方在主光源下做一次最小色差修剪（仅用于诊断 MI，不改动下发配方），
// 再计算修剪后配方在次光源下的 ΔE00，即为 MI。
type Metamerism struct {
	Reference           string  `json:"reference"`
	Test                string  `json:"test"`
	Index               float64 `json:"index"`
	RawDeltaE           float64 `json:"raw_delta_e00"`
	PrimaryTrimResidual float64 `json:"primary_trim_residual_delta_e00"`
	Pass                bool    `json:"pass"`
}

// Report 是闸口核对报告。
type Report struct {
	Lights           []color.LightResult `json:"lights"`
	Metamerism       []Metamerism        `json:"metamerism"`
	SpectralRMSE     float64             `json:"spectral_rmse"`
	SpectralMaxErr   float64             `json:"spectral_max_err"`
	MaxErrWavelength float64             `json:"max_err_wavelength_nm,omitempty"`
	WorstBands       []color.BandError   `json:"worst_bands"`
	Pass             bool                `json:"pass"`
	Reasons          []string            `json:"reasons"`
}

// Evaluate 对折算后的配方跑全光源核对 + 同色异谱指数 + 光谱偏差诊断。
func Evaluate(targetR []float64, plan *PlannedRecipe, cfg color.GateConfig) *Report {
	if len(cfg.Lights) == 0 {
		cfg.Lights = append([]string(nil), color.LightOrder...)
	}
	rep := &Report{
		Lights:     color.EvaluateLights(targetR, plan.PredictedReflectance, cfg),
		WorstBands: color.BandErrors(targetR, plan.PredictedReflectance, 3),
	}
	rep.SpectralRMSE = color.SpectralRMSE(targetR, plan.PredictedReflectance)
	if maxErr, idx := color.SpectralMaxErr(targetR, plan.PredictedReflectance); idx >= 0 {
		rep.SpectralMaxErr = maxErr
		if idx < len(color.Wavelengths) {
			rep.MaxErrWavelength = color.Wavelengths[idx]
		}
	}

	primary := cfg.Lights[0]
	for _, test := range cfg.Lights[1:] {
		mi := computeMI(targetR, plan, primary, test, cfg.MaxMI)
		rep.Metamerism = append(rep.Metamerism, mi)
	}

	rep.Pass = true
	for _, lr := range rep.Lights {
		if !lr.Pass {
			rep.Pass = false
			rep.Reasons = append(rep.Reasons, fmt.Sprintf(
				"[%s] %s 下 ΔE00=%.2f 超过限值 %.2f（客户样 L*=%.1f a*=%.1f b*=%.1f；配方 L*=%.1f a*=%.1f b*=%.1f）",
				lr.Illuminant, lr.IlluminantName, lr.DeltaE, cfg.MaxDeltaE,
				lr.TargetLab.L, lr.TargetLab.A, lr.TargetLab.B,
				lr.PredictedLab.L, lr.PredictedLab.A, lr.PredictedLab.B,
			))
		}
	}
	for _, mi := range rep.Metamerism {
		if !mi.Pass {
			rep.Pass = false
			rep.Reasons = append(rep.Reasons, fmt.Sprintf(
				"[同色异谱] %s→%s 的 MI=%.2f 超过限值 %.2f（主光源修剪残差 ΔE=%.2f；未修剪配方在 %s 下 ΔE=%.2f）",
				mi.Reference, mi.Test, mi.Index, cfg.MaxMI,
				mi.PrimaryTrimResidual, mi.Test, mi.RawDeltaE,
			))
		}
	}
	if !rep.Pass && len(rep.WorstBands) > 0 {
		parts := make([]string, 0, len(rep.WorstBands))
		for _, b := range rep.WorstBands {
			dir := "配方反射偏高(吸光不足/偏浅)"
			if b.MeanSigned < 0 {
				dir = "配方反射偏低(吸光过多/偏深)"
			}
			parts = append(parts, fmt.Sprintf("%s波段(%snm)平均偏差%.3f，%s", b.Band, b.Range, b.Mean, dir))
		}
		rep.Reasons = append(rep.Reasons, "光谱偏差集中："+strings.Join(parts, "；"))
	}
	return rep
}

// computeMI 做主光源 Lab 最小修剪并计算次光源 MI。
func computeMI(targetR []float64, plan *PlannedRecipe, primary, test string, maxMI float64) Metamerism {
	mi := Metamerism{Reference: primary, Test: test}

	if lr, found := findLight(plan.PredictedReflectance, targetR, test); found {
		mi.RawDeltaE = lr.DeltaE
	}

	trimmed := trimPrimaryLab(targetR, plan.Forward, plan.RefAmounts, primary)
	trimR := plan.Forward.PredictRef(trimmed)

	tPrim, _ := color.SpectrumLab(targetR, primary)
	pPrimTrim, _ := color.SpectrumLab(trimR, primary)
	mi.PrimaryTrimResidual = tPrim.DeltaE(pPrimTrim)

	tTest, _ := color.SpectrumLab(targetR, test)
	pTestTrim, _ := color.SpectrumLab(trimR, test)
	mi.Index = tTest.DeltaE(pTestTrim)
	mi.Pass = mi.Index <= maxMI
	return mi
}

func findLight(predR, targetR []float64, id string) (color.LightResult, bool) {
	t, ok1 := color.SpectrumLab(targetR, id)
	p, ok2 := color.SpectrumLab(predR, id)
	if !ok1 || !ok2 {
		return color.LightResult{}, false
	}
	return color.LightResult{Illuminant: id, TargetLab: t, PredictedLab: p, DeltaE: t.DeltaE(p)}, true
}

// trimPrimaryLab 用数值雅可比 + 阻尼高斯-牛顿，在非负用量下把主光源 ΔE 压到最小。
// 仅用于 MI 诊断；不修改 plan 中的下发配方。
func trimPrimaryLab(targetR []float64, fm ForwardModel, start []float64, primary string) []float64 {
	n := len(start)
	w := append([]float64(nil), start...)
	if n == 0 {
		return w
	}
	targetLab, _ := color.SpectrumLab(targetR, primary)
	labAt := func(ww []float64) color.Lab {
		r := fm.PredictRef(ww)
		l, _ := color.SpectrumLab(r, primary)
		return l
	}

	best := targetLab.DeltaE(labAt(w))
	const eps = 1e-3
	for iter := 0; iter < 40; iter++ {
		cur := labAt(w)
		r := [3]float64{targetLab.L - cur.L, targetLab.A - cur.A, targetLab.B - cur.B}

		// J 为 3×n：J[row][col] = dLab_row / d w_col。
		J := make([][]float64, 3)
		for row := range J {
			J[row] = make([]float64, n)
		}
		for j := 0; j < n; j++ {
			wp := append([]float64(nil), w...)
			wp[j] += eps
			lp := labAt(wp)
			J[0][j] = (lp.L - cur.L) / eps
			J[1][j] = (lp.A - cur.A) / eps
			J[2][j] = (lp.B - cur.B) / eps
		}

		d := solveJacobian(J, r[:])
		if d == nil {
			break
		}

		improved := false
		step := 1.0
		for ls := 0; ls < 12; ls++ {
			wn := make([]float64, n)
			for j := 0; j < n; j++ {
				wn[j] = math.Max(0, w[j]+step*d[j])
				if wn[j] > 20 {
					wn[j] = 20
				}
			}
			de := targetLab.DeltaE(labAt(wn))
			if de < best-1e-6 {
				w = wn
				best = de
				improved = true
				break
			}
			step *= 0.5
		}
		if !improved || best < 1e-3 {
			break
		}
	}
	return w
}

// solveJacobian 解最小二乘 J d ≈ r（J 为 3×n）。
// 正规方程 J^T J d = J^T r，n 通常为 3。
func solveJacobian(J [][]float64, r []float64) []float64 {
	n := len(J[0])
	G := make([][]float64, n)
	b := make([]float64, n)
	for i := 0; i < n; i++ {
		G[i] = make([]float64, n)
		for j := 0; j < n; j++ {
			s := 0.0
			for row := 0; row < len(J); row++ {
				s += J[row][i] * J[row][j]
			}
			G[i][j] = s
		}
		b[i] = 0
		for row := 0; row < len(J); row++ {
			b[i] += J[row][i] * r[row]
		}
	}
	for i := 0; i < n; i++ {
		G[i][i] += 1e-8
	}
	return gaussSolve(G, b)
}

func gaussSolve(M [][]float64, b []float64) []float64 {
	n := len(M)
	A := make([][]float64, n)
	y := append([]float64(nil), b...)
	for i := range M {
		A[i] = append([]float64(nil), M[i]...)
	}
	for col := 0; col < n; col++ {
		piv, best := col, math.Abs(A[col][col])
		for r := col + 1; r < n; r++ {
			if v := math.Abs(A[r][col]); v > best {
				best, piv = v, r
			}
		}
		if best < 1e-12 {
			return nil
		}
		if piv != col {
			A[col], A[piv] = A[piv], A[col]
			y[col], y[piv] = y[piv], y[col]
		}
		for r := col + 1; r < n; r++ {
			f := A[r][col] / A[col][col]
			A[r][col] = 0
			for c := col + 1; c < n; c++ {
				A[r][c] -= f * A[col][c]
			}
			y[r] -= f * y[col]
		}
	}
	x := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		s := y[i]
		for c := i + 1; c < n; c++ {
			s -= A[i][c] * x[c]
		}
		x[i] = s / A[i][i]
	}
	return x
}
