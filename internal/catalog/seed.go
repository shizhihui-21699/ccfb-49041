package catalog

import (
	"math"

	"dyeassist/internal/color"
)

// gauss 是归一化高斯带 exp(-((λ-μ)/σ)^2)。
func gauss(wl, mu, sigma float64) float64 {
	d := (wl - mu) / sigma
	return math.Exp(-d * d)
}

// curveFromBands 把若干 (中心, 宽度, 振幅) 高斯带叠加成 35 点曲线。
func curveFromBands(bands [][3]float64) []float64 {
	out := make([]float64, color.NWL)
	for i, wl := range color.Wavelengths {
		for _, b := range bands {
			out[i] += b[2] * gauss(wl, b[0], b[1])
		}
	}
	return out
}

// ones 生成长度 35 的全 1 曲线（无光谱色相偏差）。
func ones() []float64 {
	out := make([]float64, color.NWL)
	for i := range out {
		out[i] = 1
	}
	return out
}

// Seed 构造一份确定性的本厂演示目录。
//
// 注意：所有染料光谱系数与上染率网格都是**符合典型活性三原色物理形状的合成数据**，
// 用于打通并验证系统；投产前必须用本厂染料的标准染色实测替换
// （每个染料在标定工况染若干浓度 -> 测反射率 -> 反推 a_i(λ)；
// 上染率用残液法/萃取法按网格实测）。
func Seed() *Catalog {
	// 32S 纯棉针织漂白底布：反射率 0.90(紫端) ~ 0.93(红端)，略带底黄。
	subR := make([]float64, color.NWL)
	for i, wl := range color.Wavelengths {
		subR[i] = 0.90 + 0.03*((wl-color.WLMin)/(color.WLMax-color.WLMin))
	}

	// 活性红（类似 C.I. Reactive Red 195 谱形）：主吸收带在绿区 ~545nm。
	redCoeff := curveFromBands([][3]float64{
		{545, 42, 6.5},
		{500, 28, 1.8},
		{605, 60, 0.55},
	})
	// 活性黄（类似 C.I. Reactive Yellow 145 谱形）：主吸收蓝紫 ~425nm。
	yellowCoeff := curveFromBands([][3]float64{
		{425, 30, 7.5},
		{470, 35, 1.2},
	})
	// 活性蓝（类似 C.I. Reactive Blue 222 谱形）：主吸收红橙 ~615nm。
	blueCoeff := curveFromBands([][3]float64{
		{615, 45, 8.0},
		{555, 30, 2.2},
	})

	// 上染率实测网格：行=浴比 [1:6,1:10,1:15,1:20]，列=温度 [40,60,80,95]。
	lr := []float64{6, 10, 15, 20}
	temp := []float64{40, 60, 80, 95}

	redUptake := UptakeCurve{
		LiquorRatios: lr, TempsC: temp,
		Matrix: [][]float64{
			{0.82, 0.90, 0.92, 0.90},
			{0.78, 0.88, 0.90, 0.87},
			{0.70, 0.82, 0.85, 0.80},
			{0.62, 0.74, 0.78, 0.72},
		},
		RefLiquorRatio: 10, RefTempC: 60,
	}
	yellowUptake := UptakeCurve{
		LiquorRatios: lr, TempsC: temp,
		Matrix: [][]float64{
			{0.80, 0.88, 0.90, 0.88},
			{0.74, 0.85, 0.88, 0.84},
			{0.66, 0.78, 0.82, 0.76},
			{0.58, 0.70, 0.74, 0.68},
		},
		RefLiquorRatio: 10, RefTempC: 60,
	}
	blueUptake := UptakeCurve{
		LiquorRatios: lr, TempsC: temp,
		Matrix: [][]float64{
			{0.78, 0.86, 0.89, 0.91},
			{0.72, 0.83, 0.87, 0.89},
			{0.64, 0.76, 0.81, 0.84},
			{0.56, 0.68, 0.73, 0.78},
		},
		RefLiquorRatio: 10, RefTempC: 60,
	}

	// 蓝染料当前批号有轻微光谱色相偏差（575nm 附近略强、635nm 附近略弱）。
	blueTint := make([]float64, color.NWL)
	for i, wl := range color.Wavelengths {
		blueTint[i] = 1 + 0.035*gauss(wl, 575, 35) - 0.025*gauss(wl, 635, 28)
	}

	dyes := []Dye{
		{
			ID: "dye-red-r195", Name: "活性红 3BS", ColorIndex: "C.I. Reactive Red 195",
			Primary: "red", Coeff: redCoeff, Uptake: redUptake, RefBatchID: "batch-red-std",
			Batches: []Batch{
				{ID: "batch-red-2411", Label: "2026-11 进厂批 R2411", Arrived: "2026-11-03", Strength: 0.97},
				{ID: "batch-red-std", Label: "标准批（留样对标）", Arrived: "2026-01-10", Strength: 1.0},
			},
		},
		{
			ID: "dye-yellow-y145", Name: "活性黄 3RS", ColorIndex: "C.I. Reactive Yellow 145",
			Primary: "yellow", Coeff: yellowCoeff, Uptake: yellowUptake, RefBatchID: "batch-yellow-std",
			Batches: []Batch{
				{ID: "batch-yellow-2409", Label: "2026-09 进厂批 Y2409", Arrived: "2026-09-18", Strength: 1.03},
				{ID: "batch-yellow-std", Label: "标准批（留样对标）", Arrived: "2026-01-10", Strength: 1.0},
			},
		},
		{
			ID: "dye-blue-b222", Name: "活性蓝 BRF", ColorIndex: "C.I. Reactive Blue 222",
			Primary: "blue", Coeff: blueCoeff, Uptake: blueUptake, RefBatchID: "batch-blue-std",
			Batches: []Batch{
				{ID: "batch-blue-2410", Label: "2026-10 进厂批 B2410", Arrived: "2026-10-09", Strength: 0.99, Tint: blueTint},
				{ID: "batch-blue-std", Label: "标准批（留样对标）", Arrived: "2026-01-10", Strength: 1.0},
			},
		},
	}

	// 用本厂三原色 + 已知配方正算生成客户色样（数字孪生，保证系统闭环可验证）。
	ksSub := color.KSpectrum(subR)
	makeTarget := func(id, name, customer, note string, w map[string]float64) Target {
		ks := append([]float64(nil), ksSub...)
		for _, d := range dyes {
			wi := w[d.ID]
			for j := range ks {
				ks[j] += wi * d.Coeff[j]
			}
		}
		return Target{ID: id, Name: name, Customer: customer, Note: note, Reflectance: color.RSpectrum(ks)}
	}

	targets := []Target{
		makeTarget("t-wine", "枣红（针织裤料）", "恒泰服饰",
			"由本厂三原色标准配方正算的演示色：红1.15/黄0.22/蓝0.55（标准工况等效 %owf）",
			map[string]float64{"dye-red-r195": 1.15, "dye-yellow-y145": 0.22, "dye-blue-b222": 0.55}),
		makeTarget("t-navy", "藏青（校服针织布）", "启明制衣",
			"深蓝演示色：蓝1.70/红0.45/黄0.30",
			map[string]float64{"dye-red-r195": 0.45, "dye-yellow-y145": 0.30, "dye-blue-b222": 1.70}),
		makeTarget("t-khaki", "卡其（风衣针织里）", "原野服装",
			"黄调演示色：黄1.05/红0.32/蓝0.10",
			map[string]float64{"dye-red-r195": 0.32, "dye-yellow-y145": 1.05, "dye-blue-b222": 0.10}),
		// 高风险样：谱带更窄、峰位偏移，近似另一套染料/客户来样，
		// 不在本厂三原色系数张成的谱空间内 —— 用于演示同色异谱闸口拦截与升级。
		{
			ID: "t-metamer", Name: "灰紫（橱窗展示款）", Customer: "岚庭品牌",
			Note: "窄带偏移光谱构造的高同色异谱风险样：D65 下接近某配方，但 A/TL84 下偏差大；本厂三原色无法全光源精确复现",
			Reflectance: func() []float64 {
				ks := append([]float64(nil), ksSub...)
				sharp := curveFromBands([][3]float64{
					{432, 20, 2.6},
					{538, 24, 3.2},
					{628, 26, 3.6},
				})
				for j := range ks {
					ks[j] += sharp[j]
				}
				return color.RSpectrum(ks)
			}(),
		},
	}

	return &Catalog{
		Version:   "seed-1.0",
		UpdatedAt: "2026-12-08",
		Substrate: Substrate{
			ID: "sub-cotton-32s-bleached", Name: "32S 纯棉针织漂白坯布（本店常用底色）",
			Reflectance: subR,
		},
		Dyes:    dyes,
		Targets: targets,
	}
}
