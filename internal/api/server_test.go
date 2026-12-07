package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dyeassist/internal/api"
	"dyeassist/internal/app"
	"dyeassist/internal/catalog"
	"dyeassist/internal/mockgen"
	"dyeassist/internal/session"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	cat := catalog.Seed()
	store, err := session.NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	svc := app.New(cat, store, mockgen.New())
	srv := api.New(svc, "inprocess", "inprocess")
	return httptest.NewServer(srv.Handler())
}

func TestHealthAndUI(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var health map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || health["ok"] != true {
		t.Fatalf("health 异常: %d %v", resp.StatusCode, health)
	}

	resp2, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	html, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode != 200 || !strings.Contains(string(html), "染方助手") {
		t.Fatalf("首页未正确内嵌服务: status=%d", resp2.StatusCode)
	}
	if strings.Contains(string(html), "https://cdn") {
		t.Error("离线页面不应引用外部 CDN")
	}
}

func TestCatalogEndpoint(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/catalog")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var cat catalog.Catalog
	if err := json.NewDecoder(resp.Body).Decode(&cat); err != nil {
		t.Fatal(err)
	}
	if len(cat.Dyes) != 3 || len(cat.Targets) < 4 {
		t.Fatalf("目录内容异常: dyes=%d targets=%d", len(cat.Dyes), len(cat.Targets))
	}
}

func TestSessionGenerateTrialFlow(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	// 创建会话。
	createBody := `{"customer":"API测试","color_name":"接口闭环","target_id":"t-wine",
		"liquor_ratio":12,"temp_c":55,"fabric_mass_kg":120,
		"batch_selection":{"dye-red-r195":"batch-red-2411","dye-yellow-y145":"batch-yellow-2409","dye-blue-b222":"batch-blue-2410"}}`
	resp, err := http.Post(srv.URL+"/api/sessions", "application/json", bytes.NewBufferString(createBody))
	if err != nil {
		t.Fatal(err)
	}
	var sess session.Session
	if err := json.NewDecoder(resp.Body).Decode(&sess); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("创建会话状态码 %d", resp.StatusCode)
	}
	if len(sess.BatchSelection) != 3 {
		t.Fatal("批号选择未保存")
	}

	// 首轮生成。
	postJSON(t, srv.URL+"/api/sessions/"+sess.ID+"/generate", `{"note":""}`)
	// 模拟复样。
	trialResp := postJSON(t, srv.URL+"/api/sessions/"+sess.ID+"/trial", `{"simulated":true,"note":"api 模拟"}`)
	var trialOut struct {
		Trial session.Trial `json:"trial"`
	}
	if err := json.Unmarshal(trialResp, &trialOut); err != nil {
		t.Fatal(err)
	}
	if len(trialOut.Trial.Lights) != 3 {
		t.Fatal("复样结果应含 3 光源")
	}
	// 第二轮修订。
	gen2 := postJSON(t, srv.URL+"/api/sessions/"+sess.ID+"/generate", `{"note":"再修"}`)
	var gen2Out struct {
		Round session.Round `json:"round"`
	}
	if err := json.Unmarshal(gen2, &gen2Out); err != nil {
		t.Fatal(err)
	}
	if !gen2Out.Round.Report.Pass {
		t.Fatalf("API 闭环第2轮应通过: %v", gen2Out.Round.Report.Reasons)
	}

	// 读取会话确认持久化结构。
	resp3, err := http.Get(srv.URL + "/api/sessions/" + sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	var got session.Session
	if err := json.NewDecoder(resp3.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Rounds) != 2 || got.Status != "passed" {
		t.Fatalf("会话轮次/状态异常: rounds=%d status=%s", len(got.Rounds), got.Status)
	}

	// 404 路径。
	resp4, err := http.Get(srv.URL + "/api/sessions/S-NOPE")
	if err != nil {
		t.Fatal(err)
	}
	defer resp4.Body.Close()
	if resp4.StatusCode != 404 {
		t.Errorf("不存在会话应 404，得到 %d", resp4.StatusCode)
	}
}

func TestCreateSessionBadRequest(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/api/sessions", "application/json",
		bytes.NewBufferString(`{"color_name":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("缺少色样数据应 400，得到 %d", resp.StatusCode)
	}
}

// postJSON 发起 POST 并返回响应体（测试助手）。
func postJSON(t *testing.T, url, body string) []byte {
	t.Helper()
	resp, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		t.Fatalf("POST %s -> %d: %s", url, resp.StatusCode, string(b))
	}
	return b
}
