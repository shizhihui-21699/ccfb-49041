// Package curve 提供实测二维曲线（浴比 × 温度 -> 上染率）的插值。
// 上染率随浴比、温度非线性，不能用线性比例外推；这里在实测网格上做
// 双线性插值，网格外按端点钳制（并由调用方记录是否外推）。
package curve

import "sort"

// Grid2D 是规则二维网格：V[i][j] = f(X[i], Y[j])，X/Y 严格升序。
type Grid2D struct {
	X []float64 `json:"x"`
	Y []float64 `json:"y"`
	// V 长度 = len(X)，每个 V[i] 长度 = len(Y)。
	V [][]float64 `json:"v"`
}

// At 双线性插值求 (x,y) 处的值；超出网格范围钳到边界。
func (g Grid2D) At(x, y float64) float64 {
	if len(g.X) == 0 || len(g.Y) == 0 || len(g.V) == 0 {
		return 0
	}
	ix, fx := locate(g.X, x)
	iy, fy := locate(g.Y, y)

	// 角点。
	v00 := g.V[ix][iy]
	v10 := g.V[minIdx(ix+1, len(g.X)-1)][iy]
	v01 := g.V[ix][minIdx(iy+1, len(g.Y)-1)]
	v11 := g.V[minIdx(ix+1, len(g.X)-1)][minIdx(iy+1, len(g.Y)-1)]

	// 当 x 或 y 落在端点时 fx/fy 为 0，自然退化为一维/点值。
	vx0 := v00*(1-fx) + v10*fx
	vx1 := v01*(1-fx) + v11*fx
	return vx0*(1-fy) + vx1*fy
}

// locate 返回 x 所在区间左端点下标 i 与区间内位置 t∈[0,1]。
// x <= xs[0] 时返回 (0,0)；x >= xs[last] 时返回 (last-1,1) 语义由调用方钳制。
func locate(xs []float64, x float64) (int, float64) {
	n := len(xs)
	if x <= xs[0] {
		return 0, 0
	}
	if x >= xs[n-1] {
		return n - 2, 1
	}
	i := sort.Search(n, func(k int) bool { return xs[k] >= x }) - 1
	if i < 0 {
		i = 0
	}
	if i >= n-1 {
		return n - 2, 1
	}
	span := xs[i+1] - xs[i]
	if span == 0 {
		return i, 0
	}
	return i, (x - xs[i]) / span
}

func minIdx(a, b int) int {
	if a < b {
		return a
	}
	return b
}
