// Package api 提供配方助手的本地 HTTP 接口与内嵌网页。
package api

import (
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"dyeassist/internal/app"
)

//go:embed web/index.html
var webFS embed.FS

// Server 持有应用服务与路由。
type Server struct {
	App       *app.Service
	ModelMode string // "http" 或 "inprocess"
	ModelURL  string
	mux       *http.ServeMux
}

// New 创建 HTTP 服务器并注册路由。
func New(a *app.Service, modelMode, modelURL string) *Server {
	s := &Server{App: a, ModelMode: modelMode, ModelURL: modelURL, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler 返回 http.Handler。
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("GET /api/catalog", s.handleCatalog)
	m.HandleFunc("GET /api/sessions", s.handleListSessions)
	m.HandleFunc("POST /api/sessions", s.handleCreateSession)
	m.HandleFunc("GET /api/sessions/{id}", s.handleGetSession)
	m.HandleFunc("POST /api/sessions/{id}/generate", s.handleGenerate)
	m.HandleFunc("POST /api/sessions/{id}/trial", s.handleRecordTrial)

	m.HandleFunc("GET /", s.handleUI)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"service":    "dyeassist",
		"model_mode": s.ModelMode,
		"model_url":  s.ModelURL,
		"catalog":    s.App.Cat.Version,
	})
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.App.Cat)
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"sessions": s.App.List()})
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req app.CreateSessionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求 JSON 解析失败: "+err.Error())
		return
	}
	sess, err := s.App.CreateSession(req)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := s.App.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "会话不存在: "+id)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req app.GenerateRequest
	// 允许空 body。
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "请求 JSON 解析失败: "+err.Error())
			return
		}
	}
	round, err := s.App.Generate(r.Context(), id, req)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"round": round})
}

func (s *Server) handleRecordTrial(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req app.TrialRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求 JSON 解析失败: "+err.Error())
		return
	}
	sess, trial, err := s.App.RecordTrial(id, req)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess, "trial": trial})
}

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		log.Printf("读取内嵌页面失败: %v", err)
		http.Error(w, "ui missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

// writeAppError 把业务错误映射到合适的 HTTP 状态码。
func writeAppError(w http.ResponseWriter, err error) {
	msg := err.Error()
	code := http.StatusInternalServerError
	switch {
	case strings.Contains(msg, "不存在") || strings.Contains(msg, "没有"):
		code = http.StatusNotFound
	case strings.Contains(msg, "失败:") && (strings.Contains(msg, "调用本地模型") || strings.Contains(msg, "模型服务") || strings.Contains(msg, "模型应答")):
		code = http.StatusBadGateway
	case strings.Contains(msg, "必须") || strings.Contains(msg, "长度") || strings.Contains(msg, "非法") ||
		strings.Contains(msg, "超出") || strings.Contains(msg, "未知") || strings.Contains(msg, "无法") ||
		strings.Contains(msg, "JSON"):
		code = http.StatusBadRequest
	}
	writeError(w, code, msg)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	return dec.Decode(dst)
}
