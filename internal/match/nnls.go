// Package match 提供小规模非负最小二乘（NNLS）与 Kubelka-Munk 光谱配色求解。
//
// K/S 空间中混色对染料用量是线性的：
//
//	KS_pred(λ) = KS_sub(λ) + Σ_i w_i · a_i(λ) · tint_i(λ)
//
// 因此给定目标光谱，可在非负约束下解出各原色的等效用量。
// 这里实现 Lawson-Hanson 活跃集 NNLS（问题规模仅 35×3，纯标准库）。
package match

import (
	"math"

	"dyeassist/internal/color"
)

// NNLS 求解 min_x ||A x - b||_2，约束 x >= 0。
// A 为 m×n（A[row][col]），b 长度 m，返回 x 长度 n。
func NNLS(A [][]float64, b []float64) []float64 {
	m := len(A)
	if m == 0 {
		return nil
	}
	n := len(A[0])
	x := make([]float64, n)
	if n == 0 {
		return x
	}

	// P 为活跃（允许非零）集合。
	P := make([]bool, n)
	zeroTol := 1e-12

	for iter := 0; iter < 1000; iter++ {
		// w = A^T (b - A x)
		w := make([]float64, n)
		for j := 0; j < n; j++ {
			for i := 0; i < m; i++ {
				ax := 0.0
				for k := 0; k < n; k++ {
					ax += A[i][k] * x[k]
				}
				w[j] += A[i][j] * (b[i] - ax)
			}
		}

		// 选 Z 集合中最大的 w_j。
		jBest := -1
		wBest := 0.0
		for j := 0; j < n; j++ {
			if !P[j] && w[j] > wBest {
				wBest = w[j]
				jBest = j
			}
		}
		if jBest == -1 || wBest <= zeroTol {
			break
		}
		P[jBest] = true

		// 在 P 上反复求无约束最小二乘并维护 x_P > 0。
		for inner := 0; inner < 100; inner++ {
			pCols := activeCols(P)
			if len(pCols) == 0 {
				break
			}
			s := solveUnconstrained(A, b, x, pCols)

			// 若所有 s_P > 0，接受。
			allPos := true
			for _, j := range pCols {
				if s[j] <= 1e-10 {
					allPos = false
					break
				}
			}
			if allPos {
				for _, j := range pCols {
					x[j] = s[j]
				}
				break
			}

			// 步长 alpha：把某个非正分量拉回 0。
			alpha := math.Inf(1)
			for _, j := range pCols {
				if s[j] <= 0 && x[j]-s[j] > 1e-15 {
					a := x[j] / (x[j] - s[j])
					if a < alpha {
						alpha = a
					}
				}
			}
			if math.IsInf(alpha, 1) {
				// 数值兜底：直接置零非正分量。
				for _, j := range pCols {
					if s[j] <= 0 {
						x[j] = 0
						P[j] = false
					}
				}
				continue
			}
			for j := 0; j < n; j++ {
				x[j] += alpha * (s[j] - x[j])
			}
			for _, j := range pCols {
				if x[j] <= 1e-11 {
					x[j] = 0
					P[j] = false
				}
			}
		}
	}
	return x
}

func activeCols(P []bool) []int {
	var cols []int
	for j, on := range P {
		if on {
			cols = append(cols, j)
		}
	}
	return cols
}

// solveUnconstrained 在列集合 pCols 上解最小二乘，结果写回 s（非 P 列为 0）。
// 用正规方程 A_P^T A_P s = A_P^T b + 高斯消元。
func solveUnconstrained(A [][]float64, b []float64, xOld []float64, pCols []int) []float64 {
	n := len(A[0])
	s := make([]float64, n)
	p := len(pCols)
	if p == 0 {
		return s
	}
	// Gram 矩阵与右端。
	G := make([][]float64, p)
	rhs := make([]float64, p)
	for r := 0; r < p; r++ {
		G[r] = make([]float64, p)
		for c := 0; c < p; c++ {
			sum := 0.0
			for i := range A {
				sum += A[i][pCols[r]] * A[i][pCols[c]]
			}
			G[r][c] = sum
		}
		sum := 0.0
		for i := range A {
			sum += A[i][pCols[r]] * b[i]
		}
		rhs[r] = sum
	}
	// 微小岭正则防止病态。
	for r := 0; r < p; r++ {
		G[r][r] += 1e-10
	}
	vals := gaussianSolve(G, rhs)
	for r, j := range pCols {
		s[j] = vals[r]
	}
	_ = xOld
	return s
}

// gaussianSolve 解方阵 M x = b（带部分主元）。
func gaussianSolve(M [][]float64, b []float64) []float64 {
	n := len(M)
	A := make([][]float64, n)
	y := make([]float64, n)
	for i := 0; i < n; i++ {
		A[i] = append([]float64(nil), M[i]...)
		y[i] = b[i]
	}
	for col := 0; col < n; col++ {
		piv := col
		best := math.Abs(A[col][col])
		for r := col + 1; r < n; r++ {
			if v := math.Abs(A[r][col]); v > best {
				best, piv = v, r
			}
		}
		if best < 1e-14 {
			// 奇异：给一个最小范数风格的 0 解。
			return make([]float64, n)
		}
		if piv != col {
			A[col], A[piv] = A[piv], A[col]
			y[col], y[piv] = y[piv], y[col]
		}
		for r := col + 1; r < n; r++ {
			factor := A[r][col] / A[col][col]
			if factor == 0 {
				continue
			}
			A[r][col] = 0
			for c := col + 1; c < n; c++ {
				A[r][c] -= factor * A[col][c]
			}
			y[r] -= factor * y[col]
		}
	}
	x := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		sum := y[i]
		for c := i + 1; c < n; c++ {
			sum -= A[i][c] * x[c]
		}
		x[i] = sum / A[i][i]
	}
	return x
}

// SpectralAmounts 用目标反射率、底色反射率和各染料（已含批号光谱修正的）
// K/S 系数求解非负等效用量。coeff[i] 是第 i 个染料的 35 点 a(λ)。
func SpectralAmounts(targetR, subR []float64, coeff [][]float64) []float64 {
	m := color.NWL
	n := len(coeff)
	A := make([][]float64, m)
	b := make([]float64, m)
	ksSub := color.KSpectrum(subR)
	ksTgt := color.KSpectrum(targetR)
	for j := 0; j < m; j++ {
		A[j] = make([]float64, n)
		for i := 0; i < n; i++ {
			if j < len(coeff[i]) {
				A[j][i] = coeff[i][j]
			}
		}
		b[j] = ksTgt[j] - ksSub[j]
	}
	return NNLS(A, b)
}

// ResidualCorrection 在已有用量 prev 基础上，对"目标 KS - 实测 KS"残差
// 做 NNLS 求增量（复样调色的残差修正），返回建议的新用量。
func ResidualCorrection(targetR, measuredR, subR []float64, coeff [][]float64, prev []float64) []float64 {
	m := color.NWL
	n := len(coeff)
	A := make([][]float64, m)
	res := make([]float64, m)
	ksTgt := color.KSpectrum(targetR)
	ksMeas := color.KSpectrum(measuredR)
	_ = color.KSpectrum(subR) // 残差已直接是光谱差，底色在两边抵消
	for j := 0; j < m; j++ {
		A[j] = make([]float64, n)
		for i := 0; i < n; i++ {
			if j < len(coeff[i]) {
				A[j][i] = coeff[i][j]
			}
		}
		res[j] = ksTgt[j] - ksMeas[j]
	}
	delta := NNLS(A, res)
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		p := 0.0
		if i < len(prev) {
			p = prev[i]
		}
		out[i] = math.Max(0, p+delta[i])
	}
	return out
}
