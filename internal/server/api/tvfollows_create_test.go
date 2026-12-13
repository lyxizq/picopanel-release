package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"lz-monitor/internal/server/store"
)

// TestTVFollowCreateEmbyBounded 添加时 Emby 在库检查的同步等待封顶：Emby 假死时
// 添加应答不被拖过前端 WS 20s 超时（曾报「网络错误」而条目其实已落库）——
// 超时支先 200（未检查态），检查后台跑完再回写；Emby 正常时应答同步带结果。
func TestTVFollowCreateEmbyBounded(t *testing.T) {
	s, h, _ := taskStatusTestEnv(t)
	r := gin.New()
	r.POST("/tvfollows", h.Create)

	// 假死桩：挂住直到放行，放行后回一条 TMDB ID 7788 命中的剧
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseStub := func() { releaseOnce.Do(func() { close(release) }) }
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Items":[{"Name":"神之珠","Type":"Series","ProviderIds":{"Tmdb":"7788"}}]}`))
	}))
	t.Cleanup(stub.Close)
	t.Cleanup(releaseStub) // 先于 stub.Close 执行（LIFO）：断言失败路径也不让 Close 死等挂住的请求
	if _, err := s.CreateIntegration(store.IntegrationEmby, "家庭库", stub.URL, `{"token":"k"}`, `{}`); err != nil {
		t.Fatal(err)
	}
	old := embyCheckWait
	embyCheckWait = 300 * time.Millisecond
	t.Cleanup(func() { embyCheckWait = old })

	add := func(id int, name, orig string) (int, map[string]any, time.Duration) {
		body, _ := json.Marshal(map[string]any{"type": "tv", "tmdb_id": id, "name": name, "original_name": orig})
		req := httptest.NewRequest(http.MethodPost, "/tvfollows", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		start := time.Now()
		r.ServeHTTP(w, req)
		el := time.Since(start)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out, el
	}

	// 假死：中外两个名字都挂住，应答在封顶附近返回（远小于 WS 20s），未检查态
	code, out, el := add(7788, "神之珠", "신의 구슬")
	if code != http.StatusOK {
		t.Fatalf("添加应 200：%d %v", code, out)
	}
	if el > 3*time.Second {
		t.Fatalf("Emby 假死时添加应答不该被拖住：%v", el)
	}
	if v, _ := out["emby_checked_at"].(float64); v != 0 {
		t.Fatalf("超时支应答应为未检查态：%v", out)
	}
	id := int64(out["id"].(float64))

	// 后台检查跑完回写（桩放行 → TMDB ID 命中 → 在库）
	releaseStub()
	deadline := time.Now().Add(5 * time.Second)
	for {
		row, err := s.GetTVFollow(id)
		if err == nil && row.EmbyCheckedAt > 0 {
			if !row.InEmby || row.EmbyItemName != "神之珠" {
				t.Fatalf("晚到结果应回写在库：%+v", row)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("超时支的检查应在后台跑完回写：%v %+v", err, row)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 桩已放行即正常应答：同步带上检查结果（TMDB ID 不匹配 → 已检查但不在库）
	code, out, el = add(7799, "神之珠", "")
	if code != http.StatusOK || el > 3*time.Second {
		t.Fatalf("Emby 正常时添加应 200 且不被拖住：%d %v %v", code, el, out)
	}
	if v, _ := out["emby_checked_at"].(float64); v == 0 || out["in_emby"] != false {
		t.Fatalf("Emby 正常时应答同步带检查结果：%v", out)
	}
}
