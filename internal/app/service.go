// Package app 是业务编排层：把目录、会话存储、模型提议层和
// recipe 折算/闸口内核串成用例，供 HTTP API 与命令行演示共用。
package app

import (
	"context"
	"errors"
	"fmt"

	"dyeassist/internal/catalog"
	"dyeassist/internal/color"
	"dyeassist/internal/model"
	"dyeassist/internal/recipe"
	"dyeassist/internal/session"
)

// Service 是配方助手的应用服务。
type Service struct {
	Cat      *catalog.Catalog
	Store    *session.Store
	Proposer model.Proposer
}

// New 创建服务。
func New(cat *catalog.Catalog, store *session.Store, proposer model.Proposer) *Service {
	return &Service{Cat: cat, Store: store, Proposer: proposer}
}

// CreateSessionRequest 创建打样任务。
type CreateSessionRequest struct {
	Customer          string            `json:"customer"`
	ColorName         string            `json:"color_name"`
	TargetID          string            `json:"target_id"`
	TargetReflectance []float64         `json:"target_reflectance"`
	SubstrateID       string            `json:"substrate_id"`
	LiquorRatio       float64           `json:"liquor_ratio"`
	TempC             float64           `json:"temp_c"`
	FabricMassKg      float64           `json:"fabric_mass_kg"`
	BatchSelection    map[string]string `json:"batch_selection"`
	MaxDeltaE         float64           `json:"max_delta_e"`
	MaxMI             float64           `json:"max_mi"`
}

// CreateSession 解析色样/底色/条件并持久化任务。
func (s *Service) CreateSession(req CreateSessionRequest) (*session.Session, error) {
	targetR, targetID, targetName, err := s.resolveTarget(req)
	if err != nil {
		return nil, err
	}
	subID := req.SubstrateID
	// 当前目录只有一个本厂常用底色；未知/空 ID 一律回退默认底色。
	if subID == "" || subID != s.Cat.Substrate.ID {
		subID = s.Cat.Substrate.ID
	}

	cond := recipe.Conditions{
		LiquorRatio:  req.LiquorRatio,
		TempC:        req.TempC,
		FabricMassKg: req.FabricMassKg,
	}.Normalize()

	gate := color.DefaultGateConfig()
	if req.MaxDeltaE > 0 {
		gate.MaxDeltaE = req.MaxDeltaE
	}
	if req.MaxMI > 0 {
		gate.MaxMI = req.MaxMI
	}

	batchSel := map[string]string{}
	for _, d := range s.Cat.Dyes {
		if b, ok := req.BatchSelection[d.ID]; ok && b != "" {
			batchSel[d.ID] = b
		} else if len(d.Batches) > 0 {
			// 默认用目录中第一个批号（通常是当前进厂批）。
			batchSel[d.ID] = d.Batches[0].ID
		}
	}

	customer := req.Customer
	if customer == "" {
		customer = "未填客户"
	}
	colorName := req.ColorName
	if colorName == "" {
		colorName = targetName
	}

	sess := &session.Session{
		ID:                session.NewID(),
		CreatedAt:         session.NowStamp(),
		UpdatedAt:         session.NowStamp(),
		Customer:          customer,
		ColorName:         colorName,
		TargetID:          targetID,
		TargetReflectance: targetR,
		SubstrateID:       subID,
		Conditions:        cond,
		BatchSelection:    batchSel,
		Gate:              gate,
		Status:            "open",
	}
	if err := s.Store.Put(sess); err != nil {
		return nil, err
	}
	return sess, nil
}

func (s *Service) resolveTarget(req CreateSessionRequest) (r []float64, id, name string, err error) {
	if req.TargetID != "" {
		t, ok := s.Cat.Target(req.TargetID)
		if !ok {
			return nil, "", "", fmt.Errorf("色样 ID %q 不在目录中", req.TargetID)
		}
		return append([]float64(nil), t.Reflectance...), t.ID, t.Name, nil
	}
	if len(req.TargetReflectance) == color.NWL {
		for i, v := range req.TargetReflectance {
			if v < 0 || v > 1 {
				return nil, "", "", fmt.Errorf("自定义光谱第 %d 点反射率 %v 超出 [0,1]", i, v)
			}
		}
		name = req.ColorName
		if name == "" {
			name = "自定义客户色样"
		}
		return append([]float64(nil), req.TargetReflectance...), "", name, nil
	}
	return nil, "", "", errors.New("必须提供 target_id 或长度 35 的 target_reflectance")
}

// GenerateRequest 发起一轮（首轮或复样修订）。
type GenerateRequest struct {
	Note string `json:"note"`
}

// Generate 组装上下文 -> 调模型 -> 内核折算 -> 闸口 -> 追加轮次并持久化。
func (s *Service) Generate(ctx context.Context, sessionID string, req GenerateRequest) (*session.Round, error) {
	sess, ok := s.Store.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("会话 %s 不存在", sessionID)
	}

	mreq := s.buildModelRequest(sess, req.Note)
	promptText := model.RenderUserPrompt(mreq)

	prop, err := s.Proposer.Propose(ctx, mreq)
	if err != nil {
		return nil, err
	}
	if prop.Model == "" {
		prop.Model = "unknown"
	}

	planned, err := recipe.Plan(&prop, s.Cat, sess.Conditions, sess.BatchSelection)
	if err != nil {
		return nil, fmt.Errorf("配方折算失败: %w", err)
	}
	report := recipe.Evaluate(sess.TargetReflectance, planned, sess.Gate)

	trigger := "initial"
	if len(sess.Rounds) > 0 {
		trigger = "revision"
	}
	round := session.Round{
		Index:        len(sess.Rounds) + 1,
		CreatedAt:    session.NowStamp(),
		Trigger:      trigger,
		OperatorNote: req.Note,
		Prompt:       promptText,
		Proposal:     &prop,
		Planned:      planned,
		Report:       report,
	}
	sess.Rounds = append(sess.Rounds, round)
	if report.Pass {
		sess.Status = "passed"
	} else if len(sess.Rounds) >= 3 {
		// 连续 3 轮未过闸口，标记需人工介入/扩染料（仍可继续生成）。
		sess.Status = "escalated"
	}
	if err := s.Store.Put(sess); err != nil {
		return nil, err
	}
	return &round, nil
}

// TrialRequest 录入复样实测光谱。
type TrialRequest struct {
	RoundIndex  int             `json:"round_index"` // 0/缺省 = 最新一轮
	Reflectance []float64       `json:"reflectance"`
	Note        string          `json:"note"`
	Changes     []recipe.Change `json:"changes"`
	Simulated   bool            `json:"simulated"` // true 且未给光谱时，用该轮预测光谱当"实测"
}

// RecordTrial 把实物复样测色（或演示用数字孪生）挂到指定轮次。
func (s *Service) RecordTrial(sessionID string, req TrialRequest) (*session.Session, *session.Trial, error) {
	sess, ok := s.Store.Get(sessionID)
	if !ok {
		return nil, nil, fmt.Errorf("会话 %s 不存在", sessionID)
	}
	if len(sess.Rounds) == 0 {
		return nil, nil, errors.New("还没有配方轮次，请先生成配方")
	}
	idx := len(sess.Rounds) - 1
	if req.RoundIndex > 0 {
		idx = req.RoundIndex - 1
	}
	if idx < 0 || idx >= len(sess.Rounds) {
		return nil, nil, fmt.Errorf("轮次 %d 不存在", req.RoundIndex)
	}
	round := &sess.Rounds[idx]

	R := req.Reflectance
	if len(R) == 0 && req.Simulated && round.Planned != nil {
		R = append([]float64(nil), round.Planned.PredictedReflectance...)
	}
	if len(R) != color.NWL {
		return nil, nil, fmt.Errorf("实测反射率需要长度 %d（360-700nm@10nm），得到 %d", color.NWL, len(R))
	}

	lights := color.EvaluateLights(sess.TargetReflectance, R, sess.Gate)
	trial := &session.Trial{
		RecordedAt:   session.NowStamp(),
		RoundIndex:   round.Index,
		Reflectance:  append([]float64(nil), R...),
		Lights:       lights,
		SpectralRMSE: color.SpectralRMSE(sess.TargetReflectance, R),
		Simulated:    req.Simulated,
		Note:         req.Note,
		Changes:      req.Changes,
	}
	round.Trial = trial
	if err := s.Store.Put(sess); err != nil {
		return nil, nil, err
	}
	return sess, trial, nil
}

// Get / List 透传存储。
func (s *Service) Get(id string) (*session.Session, bool) { return s.Store.Get(id) }
func (s *Service) List() []*session.Session               { return s.Store.List() }

// buildModelRequest 把会话状态翻译成送模协议（含历史）。
func (s *Service) buildModelRequest(sess *session.Session, instruction string) model.Request {
	lightIDs := sess.Gate.Lights
	if len(lightIDs) == 0 {
		lightIDs = color.LightOrder
	}

	targetCD := model.ColorData{
		ID:          sess.TargetID,
		Name:        sess.ColorName,
		Reflectance: append([]float64(nil), sess.TargetReflectance...),
		Lab:         labMap(sess.TargetReflectance, lightIDs),
	}
	subR := s.Cat.Substrate.Reflectance
	subCD := model.ColorData{
		ID:          s.Cat.Substrate.ID,
		Name:        s.Cat.Substrate.Name,
		Reflectance: append([]float64(nil), subR...),
		Lab:         labMap(subR, lightIDs),
	}

	dyes := make([]model.DyeInfo, 0, len(s.Cat.Dyes))
	for _, d := range s.Cat.Dyes {
		batchID := sess.BatchSelection[d.ID]
		batch := d.RefBatch()
		if b, ok := d.Batch(batchID); ok {
			batch = *b
		}
		coeffAdj := make([]float64, color.NWL)
		for j := 0; j < color.NWL; j++ {
			coeffAdj[j] = d.Coeff[j] * batch.TintAt(j)
		}
		binfos := make([]model.BatchInfo, 0, len(d.Batches))
		for _, b := range d.Batches {
			binfos = append(binfos, model.BatchInfo{
				ID: b.ID, Label: b.Label, Strength: b.Strength, Tint: b.Tint,
			})
		}
		dyes = append(dyes, model.DyeInfo{
			ID:         d.ID,
			Name:       d.Name,
			ColorIndex: d.ColorIndex,
			Primary:    d.Primary,
			Coeff:      coeffAdj,
			Uptake: model.UptakeInfo{
				LiquorRatios:   append([]float64(nil), d.Uptake.LiquorRatios...),
				TempsC:         append([]float64(nil), d.Uptake.TempsC...),
				Matrix:         d.Uptake.Matrix,
				RefLiquorRatio: d.Uptake.RefLiquorRatio,
				RefTempC:       d.Uptake.RefTempC,
			},
			Batches: binfos,
		})
	}

	history := make([]model.HistoryRound, 0, len(sess.Rounds))
	for _, r := range sess.Rounds {
		h := model.HistoryRound{
			Index:           r.Index,
			Trigger:         r.Trigger,
			Note:            r.OperatorNote,
			ProposalChanges: []recipe.Change{},
		}
		if r.Proposal != nil {
			h.ProposalAmounts = map[string]float64{}
			for _, c := range r.Proposal.Components {
				h.ProposalAmounts[c.DyeID] = c.Amount
			}
			h.ProposalChanges = append([]recipe.Change(nil), r.Proposal.Changes...)
		}
		if r.Planned != nil {
			h.WeighPct = map[string]float64{}
			for _, it := range r.Planned.Items {
				h.WeighPct[it.DyeID] = it.WeighPctOWF
			}
			h.PredictedReflectance = append([]float64(nil), r.Planned.PredictedReflectance...)
		}
		if r.Report != nil {
			h.LightDeltaE = map[string]float64{}
			for _, lr := range r.Report.Lights {
				h.LightDeltaE[lr.Illuminant] = lr.DeltaE
			}
			h.GatePass = r.Report.Pass
			h.MI = map[string]float64{}
			for _, mi := range r.Report.Metamerism {
				h.MI[mi.Reference+"->"+mi.Test] = mi.Index
			}
		}
		if r.Trial != nil {
			h.TrialDeltaE = map[string]float64{}
			for _, lr := range r.Trial.Lights {
				h.TrialDeltaE[lr.Illuminant] = lr.DeltaE
			}
			h.TrialReflectance = append([]float64(nil), r.Trial.Reflectance...)
			h.TrialChanges = append([]recipe.Change(nil), r.Trial.Changes...)
		}
		history = append(history, h)
	}

	return model.Request{
		TaskID:          sess.ID,
		Customer:        sess.Customer,
		ColorName:       sess.ColorName,
		Target:          targetCD,
		Substrate:       subCD,
		Conditions:      sess.Conditions,
		SelectedBatches: sess.BatchSelection,
		Dyes:            dyes,
		Gate:            sess.Gate,
		History:         history,
		Instruction:     instruction,
	}
}

func labMap(R []float64, lights []string) map[string]model.LabData {
	out := map[string]model.LabData{}
	for _, id := range lights {
		if l, ok := color.SpectrumLab(R, id); ok {
			out[id] = model.LabData{L: l.L, A: l.A, B: l.B}
		}
	}
	return out
}
