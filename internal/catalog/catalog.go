// Package catalog 定义本厂染料目录：三原色染料的光谱 K/S 系数、
// 实测上染率曲线、进厂批号力份/光谱偏差，以及面料底色与客户色样。
//
// 种子数据由 internal/catalog/seed.go 用解析光谱生成（确定性、可复现），
// 也可用 cmd/genseed 导出 data/seed.json 供车间在真机数据校准后直接编辑加载。
package catalog

import (
	"encoding/json"
	"os"

	"dyeassist/internal/curve"
)

// Batch 是一个染料进厂批号。
type Batch struct {
	ID       string    `json:"id"`
	Label    string    `json:"label"`
	Arrived  string    `json:"arrived,omitempty"`
	Strength float64   `json:"strength"`       // 力份（相对标准批，1.0 = 标准）
	Tint     []float64 `json:"tint,omitempty"` // 光谱色相微调乘数（长度 35，缺省全 1）
}

// UptakeCurve 是某染料的实测上染率网格 U(浴比LR, 温度℃)。
// Matrix[lrIdx][tempIdx]。
type UptakeCurve struct {
	LiquorRatios   []float64   `json:"liquor_ratios"`
	TempsC         []float64   `json:"temps_c"`
	Matrix         [][]float64 `json:"matrix"`
	RefLiquorRatio float64     `json:"ref_liquor_ratio"` // 标定工况浴比
	RefTempC       float64     `json:"ref_temp_c"`       // 标定工况温度
}

// Grid 转成 curve.Grid2D。
func (u UptakeCurve) Grid() curve.Grid2D {
	return curve.Grid2D{X: u.LiquorRatios, Y: u.TempsC, V: u.Matrix}
}

// Uptake 返回给定浴比、温度下的上染率（0..1，双线性插值+边界钳制）。
func (u UptakeCurve) Uptake(liquorRatio, tempC float64) float64 {
	return u.Grid().At(liquorRatio, tempC)
}

// RefUptake 返回标定工况（标准曲线锚点）的上染率。
func (u UptakeCurve) RefUptake() float64 {
	return u.Uptake(u.RefLiquorRatio, u.RefTempC)
}

// Dye 是一种可用染料（通常是三原色之一）。
type Dye struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	ColorIndex string      `json:"color_index,omitempty"`
	Primary    string      `json:"primary"`  // red / yellow / blue
	Coeff      []float64   `json:"ks_coeff"` // a_i(λ)：标准批、标定工况下，每 1%owf 称量对应的 ΔK/S
	Uptake     UptakeCurve `json:"uptake"`
	Batches    []Batch     `json:"batches"`
	RefBatchID string      `json:"ref_batch_id"`
}

// Batch 按 ID 找批号。
func (d *Dye) Batch(id string) (*Batch, bool) {
	for i := range d.Batches {
		if d.Batches[i].ID == id {
			return &d.Batches[i], true
		}
	}
	return nil, false
}

// RefBatch 返回标准批号（找不到则取第一个）。
func (d *Dye) RefBatch() Batch {
	if b, ok := d.Batch(d.RefBatchID); ok {
		return *b
	}
	if len(d.Batches) > 0 {
		return d.Batches[0]
	}
	return Batch{ID: d.ID + "-std", Label: "标准批", Strength: 1}
}

// TintAt 返回批号在波长点 i 的光谱乘数（无 Tint 数据时为 1）。
func (b *Batch) TintAt(i int) float64 {
	if i < len(b.Tint) && b.Tint[i] > 0 {
		return b.Tint[i]
	}
	return 1
}

// Substrate 是面料底色（坯布/底布光谱）。
type Substrate struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Reflectance []float64 `json:"reflectance"`
}

// Target 是一个客户色样（测色仪导出的反射率光谱）。
type Target struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Customer    string    `json:"customer,omitempty"`
	Reflectance []float64 `json:"reflectance"`
	// Note 说明该色样的构造/来源，便于演示与校准。
	Note string `json:"note,omitempty"`
}

// Catalog 是整个厂级目录。
type Catalog struct {
	Version   string    `json:"version"`
	UpdatedAt string    `json:"updated_at,omitempty"`
	Substrate Substrate `json:"substrate"`
	Dyes      []Dye     `json:"dyes"`
	Targets   []Target  `json:"targets"`
}

// Dye 按 ID 查找。
func (c *Catalog) Dye(id string) (*Dye, bool) {
	for i := range c.Dyes {
		if c.Dyes[i].ID == id {
			return &c.Dyes[i], true
		}
	}
	return nil, false
}

// Target 按 ID 查找。
func (c *Catalog) Target(id string) (*Target, bool) {
	for i := range c.Targets {
		if c.Targets[i].ID == id {
			return &c.Targets[i], true
		}
	}
	return nil, false
}

// Load 从 JSON 文件加载目录。
func Load(path string) (*Catalog, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Catalog
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Save 把目录写成缩进 JSON。
func (c *Catalog) Save(path string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// Validate 做最小完整性校验（光谱长度、网格、批号）。
func (c *Catalog) Validate() error {
	if len(c.Dyes) == 0 {
		return ErrEmptyCatalog
	}
	for i := range c.Dyes {
		d := &c.Dyes[i]
		if len(d.Coeff) != 35 {
			return &ValidationError{Msg: "染料 " + d.ID + " 系数长度应为 35"}
		}
		if len(d.Uptake.LiquorRatios) == 0 || len(d.Uptake.TempsC) == 0 {
			return &ValidationError{Msg: "染料 " + d.ID + " 缺少上染率网格"}
		}
		if len(d.Uptake.Matrix) != len(d.Uptake.LiquorRatios) {
			return &ValidationError{Msg: "染料 " + d.ID + " 上染矩阵行数与浴比数不符"}
		}
		for _, row := range d.Uptake.Matrix {
			if len(row) != len(d.Uptake.TempsC) {
				return &ValidationError{Msg: "染料 " + d.ID + " 上染矩阵列数与温度数不符"}
			}
		}
		if len(d.Batches) == 0 {
			return &ValidationError{Msg: "染料 " + d.ID + " 缺少批号"}
		}
	}
	if len(c.Substrate.Reflectance) != 35 {
		return &ValidationError{Msg: "面料底色反射率长度应为 35"}
	}
	for _, t := range c.Targets {
		if len(t.Reflectance) != 35 {
			return &ValidationError{Msg: "色样 " + t.ID + " 反射率长度应为 35"}
		}
	}
	return nil
}

// ValidationError 目录数据校验错误。
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// ErrEmptyCatalog 空目录。
var ErrEmptyCatalog = &ValidationError{Msg: "目录中没有染料"}
