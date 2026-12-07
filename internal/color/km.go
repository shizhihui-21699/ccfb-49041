package color

import "math"

// KSFromReflectance 由反射率 R 计算 Kubelka-Munk 函数量 K/S：
//
//	K/S = (1-R)^2 / (2R)
//
// R 需在 (0,1)；内部做保护夹取。
func KSFromReflectance(r float64) float64 {
	r = Clamp01(r)
	if r < 1e-7 {
		r = 1e-7
	}
	if r > 1-1e-7 {
		r = 1 - 1e-7
	}
	return (1 - r) * (1 - r) / (2 * r)
}

// ReflectanceFromKS 是 KM 反函数：
//
//	R = 1 + K/S - sqrt((K/S)^2 + 2 K/S)
func ReflectanceFromKS(ks float64) float64 {
	if ks < 0 {
		ks = 0
	}
	r := 1 + ks - math.Sqrt(ks*ks+2*ks)
	return Clamp01(r)
}

// KSpectrum 把整条反射率光谱逐点换成 K/S 光谱。
func KSpectrum(R []float64) []float64 {
	ks := make([]float64, len(R))
	for i, r := range R {
		ks[i] = KSFromReflectance(r)
	}
	return ks
}

// RSpectrum 把整条 K/S 光谱逐点换回反射率光谱。
func RSpectrum(ks []float64) []float64 {
	r := make([]float64, len(ks))
	for i, v := range ks {
		r[i] = ReflectanceFromKS(v)
	}
	return r
}

// SpectralRMSE 计算两条等长反射率光谱的均方根误差（0..1 量纲）。
func SpectralRMSE(a, b []float64) float64 {
	n := minInt(len(a), len(b))
	if n == 0 {
		return 0
	}
	var sum float64
	for i := 0; i < n; i++ {
		d := a[i] - b[i]
		sum += d * d
	}
	return math.Sqrt(sum / float64(n))
}

// SpectralMaxErr 返回逐点绝对误差最大值及其波长下标。
func SpectralMaxErr(a, b []float64) (maxErr float64, idx int) {
	n := minInt(len(a), len(b))
	idx = -1
	for i := 0; i < n; i++ {
		if d := math.Abs(a[i] - b[i]); d > maxErr {
			maxErr, idx = d, i
		}
	}
	return
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
