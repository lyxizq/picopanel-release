package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"lz-monitor/internal/server/config"
	"lz-monitor/internal/server/store"
)

// newFinanceRouter 真实链路：真实 Register（含鉴权与家庭闸）+ 真实库 + 管理员
// 会话 + 一名家庭成员（验证资产管理 403，管理员专属 deny-by-default）。
func newFinanceRouter(t *testing.T) (*gin.Engine, string, string, *store.Store) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	s, err := store.OpenWithKey(filepath.Join(t.TempDir(), "it.db"), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.EnsureAdmin("admin", "admin123"); err != nil {
		t.Fatal(err)
	}
	u, err := s.UserByUsername("admin")
	if err != nil || u == nil {
		t.Fatal("查管理员失败")
	}
	token, err := s.CreateSession(u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser("fam", "pass1234", "user"); err != nil {
		t.Fatal(err)
	}
	fu, err := s.UserByUsername("fam")
	if err != nil || fu == nil {
		t.Fatal("查成员失败")
	}
	famTok, err := s.CreateSession(fu.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	if err := Register(r, s, nil, &config.Config{}, "test", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	return r, token, famTok, s
}

func fReq(r *gin.Engine, tok, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// TestFinanceAPI 定存收窄版接口（2026-12-01）：清单+统计、CRUD、结清、
// 成员 403 + 未登录 401；收窄前的 /finance-accounts、/finance-summary、
// /finance-trend 端点已拆除（404 由 gin 默认返回，此处不专测）。
func TestFinanceAPI(t *testing.T) {
	r, tok, famTok, _ := newFinanceRouter(t)

	// 未登录 401；家庭成员 403（/finance-* 不在 familyRoutes）
	if w := fReq(r, "", "GET", "/api/v1/finance-deposits", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应 401: %d", w.Code)
	}
	if w := fReq(r, famTok, "GET", "/api/v1/finance-deposits", ""); w.Code != http.StatusForbidden {
		t.Fatalf("成员访问资产管理应 403: %d", w.Code)
	}

	// 建定存（到期日留空自动推算；利息/本息现算随响应带回；存款人回程）
	start := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	w := fReq(r, tok, "POST", "/api/v1/finance-deposits", `{"name":"招行三年定","depositor":"张三","deposit_method":"paper","deposit_type":"国债","principal":50000,"rate":3.25,"term_months":36,"start_date":"`+start+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("建定存失败: %d %s", w.Code, w.Body.String())
	}
	var dep map[string]any
	if err := json.Unmarshal([]byte(w.Body.String()), &dep); err != nil {
		t.Fatal(err)
	}
	did := fmt.Sprint(int64(dep["id"].(float64)))
	if v, _ := dep["interest"].(float64); v != 4875 {
		t.Fatalf("利息现算异常: %v", dep["interest"])
	}
	if v, _ := dep["maturity_value"].(float64); v != 54875 {
		t.Fatalf("本息现算异常: %v", dep["maturity_value"])
	}
	if dep["depositor"] != "张三" {
		t.Fatalf("存款人回程异常: %v", dep["depositor"])
	}
	if dep["deposit_method"] != "paper" || dep["deposit_type"] != "国债" {
		t.Fatalf("方式/类型回程异常: %v/%v", dep["deposit_method"], dep["deposit_type"])
	}

	// 类型清单端点：内置四类 + 追加去重
	if w = fReq(r, tok, "GET", "/api/v1/finance-deposit-types", ""); w.Code != http.StatusOK {
		t.Fatalf("类型清单失败: %d %s", w.Code, w.Body.String())
	}
	var tb struct {
		Items []string `json:"items"`
	}
	if err := json.Unmarshal([]byte(w.Body.String()), &tb); err != nil {
		t.Fatal(err)
	}
	if len(tb.Items) != 4 || tb.Items[0] != "定期" {
		t.Fatalf("内置类型异常: %v", tb.Items)
	}
	if w = fReq(r, tok, "POST", "/api/v1/finance-deposit-types", `{"name":"大额存单"}`); w.Code != http.StatusOK {
		t.Fatalf("追加类型失败: %d %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal([]byte(w.Body.String()), &tb); err != nil {
		t.Fatal(err)
	}
	if len(tb.Items) != 5 || tb.Items[4] != "大额存单" {
		t.Fatalf("追加后清单异常: %v", tb.Items)
	}
	if w = fReq(r, famTok, "POST", "/api/v1/finance-deposit-types", `{"name":"x"}`); w.Code != http.StatusForbidden {
		t.Fatalf("成员追加类型应 403: %d", w.Code)
	}

	// 编辑（利息随本金变化；全量字段透传保持统计维度）
	w = fReq(r, tok, "PUT", "/api/v1/finance-deposits/"+did, `{"name":"招行三年定（改）","depositor":"张三","deposit_method":"paper","deposit_type":"国债","principal":60000,"rate":3.25,"term_months":36,"start_date":"`+start+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("编辑失败: %d %s", w.Code, w.Body.String())
	}
	if wBad := fReq(r, tok, "POST", "/api/v1/finance-deposits/abc/settle", `{}`); wBad.Code != http.StatusBadRequest {
		t.Fatalf("非法 ID 应 400: %d", wBad.Code)
	}
	if err := json.Unmarshal([]byte(w.Body.String()), &dep); err != nil {
		t.Fatal(err)
	}
	if v, _ := dep["interest"].(float64); v != 5850 {
		t.Fatalf("编辑后利息未刷新: %v", dep["interest"])
	}

	// 清单 + 统计
	if w = fReq(r, tok, "GET", "/api/v1/finance-deposits", ""); w.Code != http.StatusOK {
		t.Fatalf("清单失败: %d %s", w.Code, w.Body.String())
	}
	var listBody struct {
		Items []json.RawMessage `json:"items"`
		Stats struct {
			ActiveCount     int     `json:"active_count"`
			ActivePrincipal float64 `json:"active_principal"`
			ActiveInterest  float64 `json:"active_interest"`
			DueSoon         int     `json:"due_soon"`
			SettledCount    int     `json:"settled_count"`
		} `json:"stats"`
	}
	if err := json.Unmarshal([]byte(w.Body.String()), &listBody); err != nil {
		t.Fatal(err)
	}
	if len(listBody.Items) != 1 || listBody.Stats.ActiveCount != 1 || listBody.Stats.ActivePrincipal != 60000 {
		t.Fatalf("清单/统计口径异常: n=%d stats=%+v", len(listBody.Items), listBody.Stats)
	}

	// 统计图（在存口径）
	if w = fReq(r, tok, "GET", "/api/v1/finance-stats", ""); w.Code != http.StatusOK {
		t.Fatalf("统计图失败: %d %s", w.Code, w.Body.String())
	}
	var bd struct {
		ByDepositor []struct {
			Name  string
			Total float64
			Count int
		} `json:"by_depositor"`
		ByType []struct {
			Name  string
			Total float64
			Count int
		} `json:"by_type"`
		ByMethod []struct {
			Name  string
			Total float64
			Count int
		} `json:"by_method"`
	}
	if err := json.Unmarshal([]byte(w.Body.String()), &bd); err != nil {
		t.Fatal(err)
	}
	if len(bd.ByDepositor) != 1 || bd.ByDepositor[0].Name != "张三" || bd.ByDepositor[0].Total != 60000 ||
		len(bd.ByType) != 1 || bd.ByType[0].Name != "国债" ||
		len(bd.ByMethod) != 1 || bd.ByMethod[0].Name != "paper" {
		t.Fatalf("统计图口径异常: %+v", bd)
	}

	// 结清（状态置 settled、重复拒绝）
	if w = fReq(r, tok, "POST", "/api/v1/finance-deposits/"+did+"/settle", `{}`); w.Code != http.StatusOK {
		t.Fatalf("结清失败: %d %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal([]byte(w.Body.String()), &dep); err != nil {
		t.Fatal(err)
	}
	if dep["status"] != "settled" {
		t.Fatalf("结清状态异常: %v", dep["status"])
	}
	if w = fReq(r, tok, "POST", "/api/v1/finance-deposits/"+did+"/settle", `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("重复结清应 400: %d", w.Code)
	}

	// 删除
	if w = fReq(r, tok, "DELETE", "/api/v1/finance-deposits/"+did, ""); w.Code != http.StatusOK {
		t.Fatalf("删除失败: %d %s", w.Code, w.Body.String())
	}
	if w = fReq(r, tok, "GET", "/api/v1/finance-deposits", ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"id":`) {
		t.Fatalf("删除后清单应为空: %d %s", w.Code, w.Body.String())
	}
}
