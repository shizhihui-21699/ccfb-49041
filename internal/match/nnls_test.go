package match

import (
	"math"
	"testing"

	"dyeassist/internal/catalog"
	"dyeassist/internal/color"
)

func TestNNLSExact(t *testing.T) {
	// A x = b 有非负精确解 [1,2]。
	A := [][]float64{
		{1, 0},
		{0, 1},
		{1, 1},
	}
	b := []float64{1, 2, 3}
	x := NNLS(A, b)
	if len(x) != 2 || math.Abs(x[0]-1) > 1e-8 || math.Abs(x[1]-2) > 1e-8 {
		t.Fatalf("NNLS 精确解错误: %v", x)
	}
}

func TestNNLSNonNegativeConstraint(t *testing.T) {
	// 无约束最小二乘会给出负分量，NNLS 必须钳到 0。
	A := [][]float64{
		{1, 1},
		{1, 2},
		{1, 3},
	}
	b := []float64{1, 0, 0}
	x := NNLS(A, b)
	for i, v := range x {
		if v < -1e-12 {
			t.Errorf("NNLS 出现负分量 x[%d]=%v", i, v)
		}
	}
	if x[1] > 1e-6 {
		t.Errorf("第二列在该数据下应被活跃集剔除，得到 %v", x[1])
	}
}

// TestSpectralRecovery 用种子目录三原色正算一个已知配方，
// SpectralAmounts 必须把用量近似回收（线性模型 + NNLS）。
func TestSpectralRecovery(t *testing.T) {
	cat := catalog.Seed()
	ksSub := color.KSpectrum(cat.Substrate.Reflectance)
	trueW := map[string]float64{
		"dye-red-r195":    1.15,
		"dye-yellow-y145": 0.22,
		"dye-blue-b222":   0.55,
	}
	coeff := make([][]float64, 0, 3)
	ks := append([]float64(nil), ksSub...)
	for _, d := range cat.Dyes {
		coeff = append(coeff, d.Coeff)
		w := trueW[d.ID]
		for j := range ks {
			ks[j] += w * d.Coeff[j]
		}
	}
	targetR := color.RSpectrum(ks)

	got := SpectralAmounts(targetR, cat.Substrate.Reflectance, coeff)
	if len(got) != 3 {
		t.Fatalf("回收用量长度 %d", len(got))
	}
	ids := []string{"dye-red-r195", "dye-yellow-y145", "dye-blue-b222"}
	for i, id := range ids {
		want := trueW[id]
		if math.Abs(got[i]-want) > 0.01 {
			t.Errorf("染料 %s 回收用量 %.4f 与真值 %.2f 偏差过大", id, got[i], want)
		}
	}
}

func TestResidualCorrection(t *testing.T) {
	cat := catalog.Seed()
	coeff := [][]float64{cat.Dyes[0].Coeff, cat.Dyes[1].Coeff, cat.Dyes[2].Coeff}
	subR := cat.Substrate.Reflectance

	// 目标 = 真值配方；"实测" = 上一轮错误配方（全 0，即只有底色）。
	trueKS := color.KSpectrum(subR)
	for i, w := range []float64{1.0, 0.3, 0.6} {
		for j := range trueKS {
			trueKS[j] += w * coeff[i][j]
		}
	}
	targetR := color.RSpectrum(trueKS)
	measuredR := subR // 上一轮没上色

	next := ResidualCorrection(targetR, measuredR, subR, coeff, []float64{0, 0, 0})
	for i, w := range []float64{1.0, 0.3, 0.6} {
		if math.Abs(next[i]-w) > 0.02 {
			t.Errorf("残差修正分量 %d = %.4f, want %.2f", i, next[i], w)
		}
	}
}
