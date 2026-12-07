// Package model 定义配方助手与"模型"之间的协议。
//
// 车间不通外网：默认对接本机假应答服务（cmd/mockllm，OpenAI 兼容
// /v1/chat/completions）；将来部署本地真实模型（Ollama / llama.cpp /
// vLLM 等提供 OpenAI 兼容端点）时，只需改 -model-url，业务代码不变。
package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"dyeassist/internal/color"
	"dyeassist/internal/recipe"
)

// LabData 是一个光源下的 Lab。
type LabData struct {
	L float64 `json:"l"`
	A float64 `json:"a"`
	B float64 `json:"b"`
}

// ColorData 是送模的颜色数据：35 点反射率 + 各光源 Lab。
type ColorData struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Reflectance []float64          `json:"reflectance"`
	Lab         map[string]LabData `json:"lab_by_illuminant"`
}

// BatchInfo 是送模的批号信息。
type BatchInfo struct {
	ID       string    `json:"id"`
	Label    string    `json:"label"`
	Strength float64   `json:"strength"`
	Tint     []float64 `json:"tint,omitempty"`
}

// UptakeInfo 是送模的上染率曲线（模型可感知非线性，但折算由 Go 内核完成）。
type UptakeInfo struct {
	LiquorRatios   []float64   `json:"liquor_ratios"`
	TempsC         []float64   `json:"temps_c"`
	Matrix         [][]float64 `json:"matrix"`
	RefLiquorRatio float64     `json:"ref_liquor_ratio"`
	RefTempC       float64     `json:"ref_temp_c"`
}

// DyeInfo 是送模的染料能力描述。Coeff 已按所选批号光谱 tint 修正。
type DyeInfo struct {
	ID         string      `json:"dye_id"`
	Name       string      `json:"name"`
	ColorIndex string      `json:"color_index,omitempty"`
	Primary    string      `json:"primary"`
	Coeff      []float64   `json:"ks_coeff_per_ref_pct_owf"`
	Uptake     UptakeInfo  `json:"uptake_curve"`
	Batches    []BatchInfo `json:"batches"`
}

// HistoryRound 是注入下一轮提示词的历史轮次摘要。
type HistoryRound struct {
	Index                int                `json:"index"`
	Trigger              string             `json:"trigger"`
	ProposalAmounts      map[string]float64 `json:"proposal_ref_amount_pct_owf"`
	ProposalChanges      []recipe.Change    `json:"proposal_changes,omitempty"`
	WeighPct             map[string]float64 `json:"actual_weigh_pct_owf"`
	LightDeltaE          map[string]float64 `json:"gate_delta_e00_by_light"`
	GatePass             bool               `json:"gate_pass"`
	MI                   map[string]float64 `json:"metamerism_index,omitempty"`
	TrialDeltaE          map[string]float64 `json:"trial_delta_e00_by_light,omitempty"`
	TrialReflectance     []float64          `json:"trial_reflectance,omitempty"`
	PredictedReflectance []float64          `json:"predicted_reflectance,omitempty"`
	TrialChanges         []recipe.Change    `json:"trial_changes,omitempty"`
	Note                 string             `json:"note,omitempty"`
}

// Request 是一轮模型请求的完整结构化上下文。
type Request struct {
	TaskID          string            `json:"task_id"`
	Customer        string            `json:"customer"`
	ColorName       string            `json:"color_name"`
	Target          ColorData         `json:"target_sample"`
	Substrate       ColorData         `json:"fabric_base"`
	Conditions      recipe.Conditions `json:"bath_conditions"`
	SelectedBatches map[string]string `json:"selected_batches"`
	Dyes            []DyeInfo         `json:"available_dyes"`
	Gate            color.GateConfig  `json:"gate_thresholds"`
	History         []HistoryRound    `json:"history"`
	Instruction     string            `json:"operator_instruction,omitempty"`
}

// Proposer 是模型提议层抽象（HTTP 客户端 / 进程内假脑都实现它）。
type Proposer interface {
	Propose(ctx context.Context, req Request) (recipe.Proposal, error)
}

const systemPrompt = `你是针织染厂打样间的「三原色染料配方助手」，服务于棉纱/针织面料的活性染料配色。
你会收到客户色样的测色反射率光谱、面料底色、本厂三原色染料的光谱 K/S 系数、实测上染率曲线、进厂批号信息，以及此前各轮配方与复样实测结果。

你的任务：给出用本厂红/黄/蓝三原色（可含目录内其他染料）的配方建议。

严格规则：
1. 只输出一个 JSON 对象，不要输出 Markdown 之外的解释、不要调用工具。JSON 结构：
   {"components":[{"dye_id":"染料ID","amount":0.0,"note":"可选"}],"rationale":"中文依据","changes":[{"dye_id":"染料ID","from":"上轮量","to":"本轮量","reason":"调整原因"}]}
2. amount 的语义是「标准工况（浴比1:10、60℃、标准批号）下的等效用量，单位 %owf」。
   浴比/温度导致的上染率变化、批号力份折算由系统内核按实测曲线完成，你不要自行做除法折算；
   但你要利用光谱系数追求 D65、TL84（日光灯）、A（橱窗暖光）三个光源下同时匹配，避免同色异谱。
3. 复样轮必须认真阅读 history：上一轮给了什么、系统实际称了多少、闸口在哪个光源超标、复样实测偏差、
   以及人工/模型改动了什么；changes 要明确写出相对上一轮每个染料的 from→to 与原因。
4. 用量必须非负、数值合理（三原色总量通常 0.02~6 %owf）；dye_id 只能取自 available_dyes。
5. 若现有染料在所有光源下都无法逼近目标，也要给出最接近的配方，并在 rationale 中明确说明风险与建议（如增加染料/改工艺）。`

// ChatMessage 是 OpenAI 兼容聊天消息。
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// RenderUserPrompt 把结构化请求渲染成给模型的用户提示（含机器可读 JSON 与中文历史摘要）。
func RenderUserPrompt(req Request) string {
	var b strings.Builder
	b.WriteString("下面是本次打样任务的完整结构化数据。请按系统提示约定输出配方 JSON。\n\n")
	raw, _ := json.MarshalIndent(req, "", "  ")
	b.WriteString("【任务数据 JSON（机器可读，字段含义见系统提示）】\n```json\n")
	b.Write(raw)
	b.WriteString("\n```\n\n")
	b.WriteString(renderHistorySummary(req.History))
	if req.Instruction != "" {
		b.WriteString("\n【调色工本轮指令】")
		b.WriteString(req.Instruction)
		b.WriteString("\n")
	}
	b.WriteString("\n请现在输出配方 JSON（components/rationale/changes）。")
	return b.String()
}

// renderHistorySummary 生成复样历史的可读摘要，确保"上一轮改了什么"一定进入模型上下文。
func renderHistorySummary(h []HistoryRound) string {
	if len(h) == 0 {
		return "【复样历史】无：这是第一轮初配。"
	}
	var b strings.Builder
	b.WriteString("【复样历史摘要（每轮都必须据此调整）】\n")
	for _, r := range h {
		trigger := "初配"
		if r.Trigger == "revision" {
			trigger = "复样修订"
		}
		fmt.Fprintf(&b, "第%d轮（%s）：\n", r.Index, trigger)
		if len(r.ProposalAmounts) > 0 {
			b.WriteString("  - 模型建议等效量(%owf)：")
			b.WriteString(formatAmountMap(r.ProposalAmounts))
			b.WriteString("\n")
		}
		if len(r.WeighPct) > 0 {
			b.WriteString("  - 系统折算实际称量(%owf)：")
			b.WriteString(formatAmountMap(r.WeighPct))
			b.WriteString("\n")
		}
		if len(r.ProposalChanges) > 0 {
			b.WriteString("  - 本轮改动：")
			for _, c := range r.ProposalChanges {
				fmt.Fprintf(&b, "[%s %s→%s %s] ", c.DyeID, c.From, c.To, c.Reason)
			}
			b.WriteString("\n")
		}
		if len(r.TrialChanges) > 0 {
			b.WriteString("  - 实物复样人工调整：")
			for _, c := range r.TrialChanges {
				fmt.Fprintf(&b, "[%s %s→%s %s] ", c.DyeID, c.From, c.To, c.Reason)
			}
			b.WriteString("\n")
		}
		if len(r.LightDeltaE) > 0 {
			b.WriteString("  - 闸口 ΔE00：")
			for _, id := range color.LightOrder {
				if v, ok := r.LightDeltaE[id]; ok {
					fmt.Fprintf(&b, "%s=%.2f ", id, v)
				}
			}
			if r.GatePass {
				b.WriteString("（通过）")
			} else {
				b.WriteString("（未通过）")
			}
			b.WriteString("\n")
		}
		if len(r.MI) > 0 {
			b.WriteString("  - 同色异谱 MI：")
			for k, v := range r.MI {
				fmt.Fprintf(&b, "%s=%.2f ", k, v)
			}
			b.WriteString("\n")
		}
		if len(r.TrialDeltaE) > 0 {
			b.WriteString("  - 复样实测 ΔE00：")
			for _, id := range color.LightOrder {
				if v, ok := r.TrialDeltaE[id]; ok {
					fmt.Fprintf(&b, "%s=%.2f ", id, v)
				}
			}
			b.WriteString("\n")
		}
		if r.Note != "" {
			fmt.Fprintf(&b, "  - 备注：%s\n", r.Note)
		}
	}
	return b.String()
}

func formatAmountMap(m map[string]float64) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// 确定性顺序。
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%.3f", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

// BuildMessages 构造 OpenAI 兼容聊天消息。
func BuildMessages(req Request) []ChatMessage {
	return []ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: RenderUserPrompt(req)},
	}
}

// ParseProposal 从模型返回文本中提取配方 JSON（容忍 ```json 围栏与前后解释）。
func ParseProposal(content string) (recipe.Proposal, error) {
	s := strings.TrimSpace(content)
	// 优先取 ```json ... ``` 围栏。
	if idx := strings.Index(s, "```"); idx >= 0 {
		rest := s[idx+3:]
		rest = strings.TrimPrefix(rest, "json")
		if end := strings.Index(rest, "```"); end >= 0 {
			s = strings.TrimSpace(rest[:end])
		}
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return recipe.Proposal{}, fmt.Errorf("模型应答中找不到 JSON 配方: %.200s", content)
	}
	var p recipe.Proposal
	if err := json.Unmarshal([]byte(s[start:end+1]), &p); err != nil {
		return recipe.Proposal{}, fmt.Errorf("配方 JSON 解析失败: %w; 原文片段: %.200s", err, content)
	}
	if len(p.Components) == 0 {
		return recipe.Proposal{}, fmt.Errorf("配方 JSON 缺少 components")
	}
	return p, nil
}

type chatCompletionRequest struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
}

type chatCompletionResponse struct {
	Choices []struct {
		Message ChatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

// HTTPClient 是 OpenAI 兼容的本地模型客户端（假应答服务或本地真实模型）。
type HTTPClient struct {
	BaseURL string
	Model   string
	HTTP    *http.Client
}

// NewHTTPClient 创建客户端。baseURL 例如 http://127.0.0.1:8099 或
// http://127.0.0.1:11434/v1（Ollama 的 OpenAI 兼容基址）。
func NewHTTPClient(baseURL, modelName string) *HTTPClient {
	baseURL = strings.TrimRight(baseURL, "/")
	if modelName == "" {
		modelName = "fake-dye-model"
	}
	return &HTTPClient{
		BaseURL: baseURL,
		Model:   modelName,
		HTTP:    &http.Client{Timeout: 120 * time.Second},
	}
}

// chatCompletionsURL 兼容两种基址写法：
//   - http://127.0.0.1:8099        -> .../v1/chat/completions（假应答服务）
//   - http://127.0.0.1:11434/v1    -> .../v1/chat/completions（Ollama 等）
func chatCompletionsURL(base string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, "/v1") {
		return base + "/chat/completions"
	}
	return base + "/v1/chat/completions"
}

// Propose 调用 /v1/chat/completions 并解析配方。
func (c *HTTPClient) Propose(ctx context.Context, req Request) (recipe.Proposal, error) {
	body := chatCompletionRequest{
		Model:       c.Model,
		Messages:    BuildMessages(req),
		Temperature: 0.2,
		MaxTokens:   2048,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return recipe.Proposal{}, err
	}
	url := chatCompletionsURL(c.BaseURL)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return recipe.Proposal{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return recipe.Proposal{}, fmt.Errorf("调用本地模型服务 %s 失败: %w（请确认假应答服务/本地模型已启动且车间网络可达回环地址）", url, err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return recipe.Proposal{}, fmt.Errorf("模型服务返回 HTTP %d: %.500s", resp.StatusCode, string(respBytes))
	}
	var cc chatCompletionResponse
	if err := json.Unmarshal(respBytes, &cc); err != nil {
		return recipe.Proposal{}, fmt.Errorf("模型响应 JSON 解析失败: %w; 片段: %.200s", err, string(respBytes))
	}
	if cc.Error != nil && cc.Error.Message != "" {
		return recipe.Proposal{}, fmt.Errorf("模型服务报错: %s", cc.Error.Message)
	}
	if len(cc.Choices) == 0 {
		return recipe.Proposal{}, fmt.Errorf("模型响应没有 choices: %.300s", string(respBytes))
	}
	p, err := ParseProposal(cc.Choices[0].Message.Content)
	if err != nil {
		return recipe.Proposal{}, err
	}
	p.Model = c.Model
	return p, nil
}
