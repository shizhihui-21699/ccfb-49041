package color

import "sort"

// ResampleReflectance 把任意波长采样的反射率光谱线性重采样到系统标准网格
// （360..700nm @10nm，长度 NWL）。输入波长需升序；目标网格超出输入范围时
// 按端点值钳制（仪器常见 400-700 数据，360-390 段沿用 400nm 端点）。
//
// 这是测色仪文件导入（Datacolor/X-Rite 导出、CSV/Excel）后的统一入口；
// 核心计算与闸口始终在标准 35 点网格上进行。
func ResampleReflectance(wavelengths, reflectance []float64) []float64 {
	out := make([]float64, NWL)
	n := minInt(len(wavelengths), len(reflectance))
	if n == 0 {
		return out
	}
	// 按波长排序（防御乱序导入）。
	type pair struct{ w, r float64 }
	ps := make([]pair, n)
	for i := 0; i < n; i++ {
		ps[i] = pair{wavelengths[i], reflectance[i]}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].w < ps[j].w })

	for j, tw := range Wavelengths {
		if tw <= ps[0].w {
			out[j] = Clamp01(ps[0].r)
			continue
		}
		if tw >= ps[len(ps)-1].w {
			out[j] = Clamp01(ps[len(ps)-1].r)
			continue
		}
		// 找区间。
		k := sort.Search(len(ps), func(i int) bool { return ps[i].w >= tw }) - 1
		if k < 0 {
			k = 0
		}
		p0, p1 := ps[k], ps[k+1]
		span := p1.w - p0.w
		t := 0.0
		if span > 0 {
			t = (tw - p0.w) / span
		}
		out[j] = Clamp01(p0.r*(1-t) + p1.r*t)
	}
	return out
}
