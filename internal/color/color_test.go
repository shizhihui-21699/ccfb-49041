package color

import (
	"math"
	"testing"
)

// de2000Vectors 是两组独立权威锚点：
//  1. Sharma et al. (2005) 公开测试表前三行（最复杂的高彩度行，
//     同时覆盖 G 因子、色相 wrap、T/RT、SL/SC/SH 各项），期望值精确到 4 位；
//  2. Bruce Lindbloom 色差计算器 ground-truth（经 go-colorful 测试表转录，
//     其 Lab 为归一化量纲，这里已 ×100 还原为标准 L*a*b*）。
var de2000Vectors = []struct {
	l1, a1, b1, l2, a2, b2, want float64
	tol                          float64
}{
	// --- Sharma 2005 Table I（容差 0.002）---
	{50, 2.6772, -79.7751, 50, 0, -82.7485, 2.0425, 0.002},
	{50, 3.1571, -77.2803, 50, 0, -82.7485, 2.8615, 0.002},
	{50, 2.8361, -74.0200, 50, 0, -82.7485, 3.4412, 0.002},
	// --- Lindbloom ground truth（go-colorful dists 表，d00*100；容差放宽到 0.02
	//     以吸收其经 sRGB 往返的微小量化）---
	{100, 0, 0, 93.1390, -35.3319, -10.8946, 23.528129, 0.02},
	{72.0892, 65.1673, -42.2133, 97.7637, -16.5795, 60.2017, 75.175896, 0.05},
	{90.6026, -60.0870, 49.8993, 53.3890, 0, 0, 39.960503, 0.02},
	{87.7347, -86.1827, 83.1793, 53.2408, 80.0925, 67.2032, 86.608245, 0.05}, // 纯绿 vs 纯红
}

func TestDeltaE2000KnownVectors(t *testing.T) {
	for _, v := range de2000Vectors {
		got := DeltaE2000(v.l1, v.a1, v.b1, v.l2, v.a2, v.b2)
		tol := v.tol
		if tol == 0 {
			tol = 0.002
		}
		if math.Abs(got-v.want) > tol {
			t.Errorf("ΔE2000(%v,%v,%v vs %v,%v,%v)=%.4f, want %.4f (tol %.3f)",
				v.l1, v.a1, v.b1, v.l2, v.a2, v.b2, got, v.want, tol)
		}
		// 对称性。
		rev := DeltaE2000(v.l2, v.a2, v.b2, v.l1, v.a1, v.b1)
		if math.Abs(rev-got) > 1e-9 {
			t.Errorf("ΔE2000 不对称: %.6f != %.6f", got, rev)
		}
	}
}

func TestDeltaE2000Identity(t *testing.T) {
	for _, l := range []Lab{{L: 0, A: 0, B: 0}, {L: 80, A: 20, B: -30}, {L: 100, A: -5, B: 5}} {
		if d := l.DeltaE(l); d != 0 {
			t.Errorf("同色 ΔE 应为 0，得到 %v", d)
		}
	}
}

func TestWhiteReflectanceIsNeutralLab(t *testing.T) {
	white := make([]float64, NWL)
	for i := range white {
		white[i] = 1
	}
	for _, id := range LightOrder {
		l, ok := SpectrumLab(white, id)
		if !ok {
			t.Fatalf("光源 %s 缺失", id)
		}
		if math.Abs(l.L-100) > 1e-6 || math.Abs(l.A) > 1e-6 || math.Abs(l.B) > 1e-6 {
			t.Errorf("完美反射体在 %s 下应为 Lab(100,0,0)，得到 %+v", id, l)
		}
	}
}

func TestKMRoundTrip(t *testing.T) {
	for _, r := range []float64{0.05, 0.2, 0.5, 0.8, 0.95} {
		back := ReflectanceFromKS(KSFromReflectance(r))
		if math.Abs(back-r) > 1e-12 {
			t.Errorf("KM 往返不一致: r=%.3f -> %.12f", r, back)
		}
	}
}

func TestResampleReflectance(t *testing.T) {
	// 恒定光谱。
	wls := []float64{400, 450, 500, 600, 700}
	rs := []float64{0.5, 0.5, 0.5, 0.5, 0.5}
	out := ResampleReflectance(wls, rs)
	if len(out) != NWL {
		t.Fatalf("重采样长度 %d != %d", len(out), NWL)
	}
	for i, v := range out {
		if math.Abs(v-0.5) > 1e-12 {
			t.Errorf("点 %d 恒定重采样得到 %v", i, v)
		}
	}
	// 线性区间：400nm=0.2, 450nm=0.8。
	// 网格下标 i 对应波长 360+10i：420nm -> i=6（t=.4 -> 0.44）；
	// 430nm -> i=7（t=.6 -> 0.56）；410nm -> i=5（t=.2 -> 0.32）。
	out2 := ResampleReflectance([]float64{400, 450}, []float64{0.2, 0.8})
	if math.Abs(out2[6]-0.44) > 1e-9 { // 420nm
		t.Errorf("420nm 重采样 = %v, want 0.44", out2[6])
	}
	if math.Abs(out2[7]-0.56) > 1e-9 { // 430nm
		t.Errorf("430nm 重采样 = %v, want 0.56", out2[7])
	}
	if math.Abs(out2[5]-0.32) > 1e-9 { // 410nm
		t.Errorf("410nm 重采样 = %v, want 0.32", out2[5])
	}
	// 范围外钳制：360-390（i=0..3）沿用 400nm 端点 0.2。
	for i := 0; i < 4; i++ {
		if math.Abs(out2[i]-0.2) > 1e-12 {
			t.Errorf("低频端钳制点 i=%d = %v, want 0.2", i, out2[i])
		}
	}
	// 700nm 网格点超出 450 输入端点，钳到 0.8（i=34）。
	if math.Abs(out2[34]-0.8) > 1e-12 {
		t.Errorf("高频端钳制点 = %v, want 0.8", out2[34])
	}
}

func TestBandErrorsOrdering(t *testing.T) {
	target := make([]float64, NWL)
	pred := make([]float64, NWL)
	for i := range target {
		target[i] = 0.8
		pred[i] = 0.8
	}
	// 在绿区制造偏差。
	for i, wl := range Wavelengths {
		if wl >= 520 && wl <= 560 {
			pred[i] = 0.5
		}
	}
	bands := BandErrors(target, pred, 2)
	if len(bands) != 2 {
		t.Fatalf("应返回前 2 个偏差段，得到 %d", len(bands))
	}
	if bands[0].Band != "绿" {
		t.Errorf("偏差最大段应为绿，得到 %s（mean=%.3f）", bands[0].Band, bands[0].Mean)
	}
	if bands[0].MeanSigned > 0 {
		t.Errorf("配方反射偏低时 MeanSigned 应为负，得到 %v", bands[0].MeanSigned)
	}
}
