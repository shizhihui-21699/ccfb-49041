// Package color 实现染色配色所需的颜色科学基础：
// 10nm 间隔可见光谱、CIE 1931 2° 观察者、多光源 SPD、
// 光谱反射率 -> XYZ -> CIE Lab、CIEDE2000 色差、Kubelka-Munk 混色。
//
// 全部只依赖标准库，便于车间内网离线编译部署。
package color

import "math"

// StepNM 是种子数据与测色数据采用的波长间隔（nm）。
const StepNM = 10

// WLMin / WLMax 为光谱范围（含端点）。
const WLMin = 360.0
const WLMax = 700.0

// NWL 是波长点数：360,370,...,700 共 35 点。
const NWL = int((WLMax-WLMin)/StepNM) + 1

// Wavelengths 返回 360..700nm、步长 10nm 的波长表（长度 35）。
var Wavelengths = func() []float64 {
	wl := make([]float64, NWL)
	for i := range wl {
		wl[i] = WLMin + float64(i)*StepNM
	}
	return wl
}()

// Clamp01 把反射率/系数等夹到 [0,1]。
func Clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

func deg2rad(d float64) float64 { return d * math.Pi / 180 }
func rad2deg(r float64) float64 { return r * 180 / math.Pi }

// Lab 是 CIE L*a*b* 颜色。
type Lab struct {
	L float64 `json:"l"`
	A float64 `json:"a"`
	B float64 `json:"b"`
}

// Illuminant 描述一个光源的相对光谱功率分布（长度 NWL）。
type Illuminant struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	SPD  []float64 `json:"spd"`
	// Approx 为 true 表示该 SPD 是工程近似（如 TL84 合成表），
	// 上线前应替换为对色灯箱实测 SPD。
	Approx bool `json:"approx,omitempty"`
}

// 以下 CIE 1931 标准色度观察者颜色匹配函数（10nm 表，360-700）。
// 数值为行业通用标准表，积分时 Δλ 与归一化常数抵消，不影响 Lab。
var cmfX = []float64{
	0.000129, 0.000578, 0.001368, 0.004243, 0.014310, // 360-400
	0.043510, 0.134380, 0.283900, 0.348280, 0.336200, // 410-450
	0.290800, 0.195360, 0.095640, 0.032010, 0.004900, // 460-500
	0.009300, 0.063270, 0.165500, 0.290400, 0.433450, // 510-550
	0.594500, 0.762100, 0.916300, 1.026300, 1.062200, // 560-600
	1.002600, 0.854450, 0.642400, 0.447900, 0.283500, // 610-650
	0.164900, 0.087400, 0.046770, 0.022700, 0.011359, // 660-700
}

var cmfY = []float64{
	0.000004, 0.000017, 0.000121, 0.000396, 0.000400,
	0.001210, 0.004000, 0.011600, 0.023000, 0.038000,
	0.060000, 0.090980, 0.139020, 0.208020, 0.323000,
	0.503000, 0.710000, 0.862000, 0.954000, 0.994950,
	0.995000, 0.952000, 0.870000, 0.757000, 0.631000,
	0.503000, 0.381000, 0.265000, 0.175000, 0.107000,
	0.061000, 0.032000, 0.017000, 0.008210, 0.004102,
}

var cmfZ = []float64{
	0.000606, 0.002707, 0.006450, 0.020050, 0.067850,
	0.207400, 0.645600, 1.385600, 2.074000, 2.348000,
	2.198000, 1.747100, 1.120000, 0.607400, 0.323000,
	0.158200, 0.078250, 0.042160, 0.020300, 0.008750,
	0.003900, 0.002100, 0.001700, 0.001100, 0.000800,
	0.000340, 0.000190, 0.000050, 0.000010, 0.000000,
	0.000000, 0.000000, 0.000000, 0.000000, 0.000000,
}

// planckSPD 计算黑体在温度 T(K) 下、各网格波长处的相对光谱功率。
// λ 内部换算为米，常数 c2 = hc/k ≈ 1.438777e-2 m·K。
func planckSPD(tempK float64) []float64 {
	const c2 = 1.438776877e-2
	spd := make([]float64, NWL)
	for i, wlNm := range Wavelengths {
		lamM := wlNm * 1e-9
		exp := math.Exp(c2 / (lamM * tempK))
		spd[i] = 1 / (math.Pow(lamM, 5) * (exp - 1))
	}
	return spd
}

// gaussian 在网格上生成高斯带（μ,σ 单位 nm），用于合成近似 TL84。
func gaussianSPD(mu, sigma, amp float64) []float64 {
	out := make([]float64, NWL)
	for i, wl := range Wavelengths {
		d := (wl - mu) / sigma
		out[i] = amp * math.Exp(-d*d)
	}
	return out
}

func addSPD(dsts ...[]float64) []float64 {
	out := make([]float64, NWL)
	for _, s := range dsts {
		for i := range out {
			out[i] += s[i]
		}
	}
	return out
}

// d65SPD 是 CIE D65（6504K 平均日光）10nm 相对 SPD 标准表（560nm≈100 归一）。
var d65SPD = []float64{
	46.37, 49.97, 50.00, 54.65, 82.75,
	91.49, 93.43, 86.70, 104.86, 117.01,
	117.81, 114.86, 115.92, 108.81, 109.35,
	107.80, 104.79, 107.69, 104.41, 104.05,
	100.00, 96.33, 95.79, 88.69, 90.01,
	89.60, 87.70, 83.29, 83.70, 80.03,
	80.21, 82.28, 78.28, 69.72, 71.61,
}

// tl84SPD 是 TL84 细管荧光灯的工程近似：4000K 连续底谱 +
// 汞线/荧光粉峰（435、545、611nm）。仅用于离线演示同色异谱核对，
// 正式使用必须用本厂对色灯箱 TL84 通道实测 SPD 替换。
var tl84SPD = func() []float64 {
	base := planckSPD(4000)
	// 把黑体底谱缩放到与峰量级协调。
	mx := 0.0
	for _, v := range base {
		if v > mx {
			mx = v
		}
	}
	for i := range base {
		base[i] = base[i] / mx * 0.55
	}
	return addSPD(base,
		gaussianSPD(435, 7, 1.15),
		gaussianSPD(545, 9, 1.55),
		gaussianSPD(580, 14, 0.55),
		gaussianSPD(611, 11, 1.05),
	)
}()

// Illuminants 是系统内置光源表。键为光源 ID。
var Illuminants = map[string]*Illuminant{
	"D65": {
		ID: "D65", Name: "D65 标准日光（对色灯箱·日光）", SPD: d65SPD,
	},
	"TL84": {
		ID: "TL84", Name: "TL84 日光灯（商场荧光灯）", SPD: tl84SPD, Approx: true,
	},
	"A": {
		ID: "A", Name: "A 光源 2856K（橱窗/钨丝暖光）", SPD: planckSPD(2856),
	},
}

// LightOrder 定义闸口默认核对顺序（主光源在前）。
var LightOrder = []string{"D65", "TL84", "A"}

// GetIlluminant 按 ID 取光源，找不到返回 nil。
func GetIlluminant(id string) *Illuminant {
	return Illuminants[id]
}

// spectrumXYZ 把反射率光谱在指定光源下积分成（已按 Y=100 归一的）XYZ。
// 返回的白场点为 (Xn, 100, Zn)。
func spectrumXYZ(R []float64, il *Illuminant) (x, y, z, xn, zn float64) {
	var X, Y, Z, Xn, Yn, Zn float64
	for i := 0; i < NWL && i < len(R); i++ {
		r := Clamp01(R[i])
		s := il.SPD[i]
		X += s * r * cmfX[i]
		Y += s * r * cmfY[i]
		Z += s * r * cmfZ[i]
		Xn += s * cmfX[i]
		Yn += s * cmfY[i]
		Zn += s * cmfZ[i]
	}
	scale := 100.0 / Yn // 完美反射体 Y=100
	return X * scale, Y * scale, Z * scale, Xn * scale, Zn * scale
}

// XYZToLab 用给定白场把 XYZ 转 CIE Lab（D65/A 等各自白场）。
func XYZToLab(x, y, z, xn, yn, zn float64) Lab {
	f := func(t float64) float64 {
		const delta = 6.0 / 29.0
		if t > delta*delta*delta {
			return math.Cbrt(t)
		}
		return t/(3*delta*delta) + 4.0/29.0
	}
	fx, fy, fz := f(x/xn), f(y/yn), f(z/zn)
	return Lab{
		L: 116*fy - 16,
		A: 500 * (fx - fy),
		B: 200 * (fy - fz),
	}
}

// SpectrumLab 计算反射率光谱在指定光源下的 Lab。
func SpectrumLab(R []float64, lightID string) (Lab, bool) {
	il := GetIlluminant(lightID)
	if il == nil {
		return Lab{}, false
	}
	x, y, z, xn, zn := spectrumXYZ(R, il)
	return XYZToLab(x, y, z, xn, 100, zn), true
}

// LabByLights 计算同一光谱在一组光源下的 Lab。
func LabByLights(R []float64, lightIDs []string) map[string]Lab {
	out := make(map[string]Lab, len(lightIDs))
	for _, id := range lightIDs {
		if l, ok := SpectrumLab(R, id); ok {
			out[id] = l
		}
	}
	return out
}
