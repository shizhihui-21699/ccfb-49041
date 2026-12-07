package color

import "math"

// DeltaE2000 计算 CIEDE2000 色差（kL=kC=kH=1）。
// 参考实现：Sharma, Wu, Dalal (2005) "The CIEDE2000 Color-Difference Formula"。
func DeltaE2000(l1, a1, b1, l2, a2, b2 float64) float64 {
	const kL, kC, kH = 1.0, 1.0, 1.0

	c1 := math.Hypot(a1, b1)
	c2 := math.Hypot(a2, b2)
	cBar := (c1 + c2) / 2
	cBar7 := math.Pow(cBar, 7)
	const twentyFive7 = 6103515625.0 // 25^7
	g := 0.5 * (1 - math.Sqrt(cBar7/(cBar7+twentyFive7)))

	a1p := a1 * (1 + g)
	a2p := a2 * (1 + g)
	c1p := math.Hypot(a1p, b1)
	c2p := math.Hypot(a2p, b2)

	h1p := hueAngleDeg(b1, a1p)
	h2p := hueAngleDeg(b2, a2p)

	dLp := l2 - l1
	dCp := c2p - c1p

	var dhp float64
	if c1p*c2p == 0 {
		dhp = 0
	} else {
		dhp = h2p - h1p
		if dhp > 180 {
			dhp -= 360
		} else if dhp < -180 {
			dhp += 360
		}
	}
	dHp := 2 * math.Sqrt(c1p*c2p) * math.Sin(deg2rad(dhp/2))

	lBarp := (l1 + l2) / 2
	cBarp := (c1p + c2p) / 2

	var hBarp float64
	if c1p*c2p == 0 {
		// 色相不确定时按标准约定取两角之和。
		hBarp = h1p + h2p
	} else {
		hSum := h1p + h2p
		if math.Abs(h1p-h2p) > 180 {
			if hSum < 360 {
				hBarp = (hSum + 360) / 2
			} else {
				hBarp = (hSum - 360) / 2
			}
		} else {
			hBarp = hSum / 2
		}
	}

	t := 1 -
		0.17*math.Cos(deg2rad(hBarp-30)) +
		0.24*math.Cos(deg2rad(2*hBarp)) +
		0.32*math.Cos(deg2rad(3*hBarp+6)) -
		0.20*math.Cos(deg2rad(4*hBarp-63))

	dTheta := 30 * math.Exp(-math.Pow((hBarp-275)/25, 2))
	rC := 2 * math.Sqrt(math.Pow(cBarp, 7)/(math.Pow(cBarp, 7)+twentyFive7))
	sL := 1 + (0.015*(lBarp-50)*(lBarp-50))/math.Sqrt(20+(lBarp-50)*(lBarp-50))
	sC := 1 + 0.045*cBarp
	sH := 1 + 0.015*cBarp*t
	rT := -math.Sin(deg2rad(2*dTheta)) * rC

	termL := dLp / (kL * sL)
	termC := dCp / (kC * sC)
	termH := dHp / (kH * sH)
	return math.Sqrt(termL*termL + termC*termC + termH*termH + rT*termC*termH)
}

// DeltaE 是两个 Lab 颜色的 CIEDE2000 色差。
func (l Lab) DeltaE(other Lab) float64 {
	return DeltaE2000(l.L, l.A, l.B, other.L, other.A, other.B)
}

// hueAngleDeg 返回 atan2(b,a) 归一化到 [0,360) 的色相角。
func hueAngleDeg(b, a float64) float64 {
	h := rad2deg(math.Atan2(b, a))
	if h < 0 {
		h += 360
	}
	return h
}
