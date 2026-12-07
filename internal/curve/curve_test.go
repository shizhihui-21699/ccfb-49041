package curve

import "testing"

func TestGrid2DBilinear(t *testing.T) {
	// f(x,y) = x + 2y，网格 x∈{0,10}, y∈{0,10}。
	g := Grid2D{
		X: []float64{0, 10},
		Y: []float64{0, 10},
		V: [][]float64{
			{0, 20},  // x=0:  y=0 ->0, y=10 ->20
			{10, 30}, // x=10: y=0 ->10, y=10 ->30
		},
	}
	cases := []struct {
		x, y, want float64
	}{
		{0, 0, 0},
		{10, 10, 30},
		{5, 5, 15}, // 5 + 2*5
		{0, 5, 10},
		{10, 5, 20},
		{5, 0, 5},
		{5, 10, 25},
	}
	for _, c := range cases {
		got := g.At(c.x, c.y)
		if abs(got-c.want) > 1e-9 {
			t.Errorf("At(%v,%v)=%.6f want %.6f", c.x, c.y, got, c.want)
		}
	}
}

func TestGrid2DClamp(t *testing.T) {
	g := Grid2D{
		X: []float64{10, 20},
		Y: []float64{40, 60},
		V: [][]float64{
			{0.8, 0.9},
			{0.7, 0.8},
		},
	}
	if got := g.At(5, 50); abs(got-0.85) > 1e-9 { // x 钳到 10，y=50 中间
		t.Errorf("左下外推钳制错误: %v", got)
	}
	if got := g.At(30, 100); abs(got-0.8) > 1e-9 { // 双端钳到角 (20,60)=0.8
		t.Errorf("右上外推钳制错误: %v", got)
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
