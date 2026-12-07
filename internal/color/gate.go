package color

// GateConfig 是多光源核对闸口的阈值配置。
//
// MaxDeltaE：任一光源下配方与客户样的 CIEDE2000 色差上限（染色行业常用 1.0~1.5）。
// MaxMI：同色异谱指数（主光源配色修正后、次光源下的 ΔE00）上限。
// Lights：参与核对的光源 ID，顺序即报告顺序，第一个作为主光源。
type GateConfig struct {
	MaxDeltaE float64  `json:"max_delta_e"`
	MaxMI     float64  `json:"max_mi"`
	Lights    []string `json:"lights"`
}

// DefaultGateConfig 返回工厂打样常用的保守阈值。
func DefaultGateConfig() GateConfig {
	return GateConfig{
		MaxDeltaE: 1.5,
		MaxMI:     1.0,
		Lights:    append([]string(nil), LightOrder...),
	}
}

// LightResult 是单个光源下的核对结果。
type LightResult struct {
	Illuminant     string  `json:"illuminant"`
	IlluminantName string  `json:"illuminant_name"`
	TargetLab      Lab     `json:"target_lab"`
	PredictedLab   Lab     `json:"predicted_lab"`
	DeltaE         float64 `json:"delta_e00"`
	Pass           bool    `json:"pass"`
}

// EvaluateLights 对目标光谱与配方预测光谱在各光源下分别算 Lab 与 ΔE00。
func EvaluateLights(targetR, predR []float64, cfg GateConfig) []LightResult {
	lights := cfg.Lights
	if len(lights) == 0 {
		lights = LightOrder
	}
	results := make([]LightResult, 0, len(lights))
	for _, id := range lights {
		il := GetIlluminant(id)
		tLab, ok1 := SpectrumLab(targetR, id)
		pLab, ok2 := SpectrumLab(predR, id)
		if il == nil || !ok1 || !ok2 {
			results = append(results, LightResult{
				Illuminant: id, IlluminantName: id,
				Pass: false,
			})
			continue
		}
		results = append(results, LightResult{
			Illuminant:     id,
			IlluminantName: il.Name,
			TargetLab:      tLab,
			PredictedLab:   pLab,
			DeltaE:         tLab.DeltaE(pLab),
			Pass:           tLab.DeltaE(pLab) <= cfg.MaxDeltaE,
		})
	}
	return results
}

// BandError 是一个波长区段的光谱偏差统计，用于给模型/调色工指方向。
type BandError struct {
	Band       string  `json:"band"`
	Range      string  `json:"range_nm"`
	Mean       float64 `json:"mean_abs_err"`
	Max        float64 `json:"max_abs_err"`
	MeanSigned float64 `json:"mean_signed_err"` // 正=配方反射率偏高（偏浅/少吸光）
}

// BandDefinitions 把可见光谱分成 7 个习惯色段。
var BandDefinitions = []struct {
	Name string
	Lo   float64
	Hi   float64
}{
	{"紫", 360, 430},
	{"蓝", 430, 490},
	{"青", 490, 520},
	{"绿", 520, 560},
	{"黄", 560, 590},
	{"橙", 590, 620},
	{"红", 620, 700},
}

// BandErrors 统计各波段反射率偏差，按平均绝对误差降序返回（最多 limit 段）。
func BandErrors(targetR, predR []float64, limit int) []BandError {
	var out []BandError
	for _, b := range BandDefinitions {
		var sumAbs, sumSigned, maxErr float64
		n := 0
		for i, wl := range Wavelengths {
			if wl < b.Lo || wl > b.Hi || i >= len(targetR) || i >= len(predR) {
				continue
			}
			d := predR[i] - targetR[i]
			sumAbs += abs(d)
			sumSigned += d
			if ad := abs(d); ad > maxErr {
				maxErr = ad
			}
			n++
		}
		if n == 0 {
			continue
		}
		out = append(out, BandError{
			Band:       b.Name,
			Range:      formatRange(b.Lo, b.Hi),
			Mean:       sumAbs / float64(n),
			Max:        maxErr,
			MeanSigned: sumSigned / float64(n),
		})
	}
	// 简单选择排序降序（段数很少）。
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Mean > out[i].Mean {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func formatRange(lo, hi float64) string {
	return itoa(int(lo)) + "-" + itoa(int(hi))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
