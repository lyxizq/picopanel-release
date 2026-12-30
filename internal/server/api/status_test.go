package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"lz-monitor/internal/proto"
	"lz-monitor/internal/server/store"
)

// TestStatusGet 自监控字段：模式计数、服务器统计、精确行数、运行时长。
func TestStatusGet(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, err := store.OpenWithKey(filepath.Join(t.TempDir(), "test.db"), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.CreateServer("agent-1", "10.0.0.1:19100", "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateNodeServer("node-1", "10.0.0.2:10200", "", 0); err != nil {
		t.Fatal(err)
	}
	// 行数是清理循环维护的精确统计缓存：写 3 条明细、统计一次，接口回 3
	//（旧实现现算 MAX(rowid)，归档删除后不降）。InsertMetric 不回写 servers，
	// 两台仍是「从未上报」
	for i := 0; i < 3; i++ {
		if err := s.InsertMetric(999, int64(1700000100+i*10), &proto.Report{CPU: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RefreshRowCounts(); err != nil {
		t.Fatal(err)
	}
	h := &StatusHandler{st: s, dbPath: "/nonexistent/lz.db", version: "vtest",
		startedAt: time.Now().Add(-90 * time.Second), offlineAfter: 120}
	r := gin.New()
	r.GET("/status", h.Get)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/status", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 %d: %s", w.Code, w.Body.String())
	}
	var res struct {
		Runtime struct {
			Version string `json:"version"`
			Uptime  int64  `json:"uptime"`
			Now     int64  `json:"now"`
		} `json:"runtime"`
		DB struct {
			Retention     int   `json:"retention"`
			Rows          int64 `json:"rows"`
			ArchiveRows   int64 `json:"archive_rows"`
			RowsCountedAt int64 `json:"rows_counted_at"`
			VacuumOK      *bool `json:"vacuum_ok"`
			FreeBytes     int64 `json:"free_bytes"`
			PageSize      int   `json:"page_size"`
		} `json:"db"`
		Overview struct {
			Servers   int            `json:"servers"`
			Online    int            `json:"online"`
			Offline   int            `json:"offline"`
			Disabled  int            `json:"disabled"`
			ModeCount map[string]int `json:"mode_count"`
		} `json:"overview"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Runtime.Version != "vtest" {
		t.Fatalf("version: %s", res.Runtime.Version)
	}
	if res.Runtime.Uptime < 89 || res.Runtime.Uptime > 95 {
		t.Fatalf("uptime 应约 90s: %d", res.Runtime.Uptime)
	}
	if res.DB.Retention != 90 {
		t.Fatalf("默认保留 90 天: %d", res.DB.Retention)
	}
	if res.Overview.Servers != 2 || res.Overview.ModeCount["agent"] != 1 || res.Overview.ModeCount["node"] != 1 {
		t.Fatalf("模式计数错误: servers=%d modes=%v", res.Overview.Servers, res.Overview.ModeCount)
	}
	// 两台从未上报：均为离线（未停用）
	if res.Overview.Online != 0 || res.Overview.Offline != 2 || res.Overview.Disabled != 0 {
		t.Fatalf("在线统计错误: %+v", res.Overview)
	}
	if res.DB.Rows != 3 || res.DB.ArchiveRows != 0 || res.DB.RowsCountedAt == 0 {
		t.Fatalf("行数应为精确统计值 3: %+v", res.DB)
	}
	// 空间回收口径：store.Open 建出的库应已处于增量回收模式；空闲页/页大小
	// 是 O(1) PRAGMA，轮询可调
	if res.DB.VacuumOK == nil || !*res.DB.VacuumOK || res.DB.PageSize <= 0 || res.DB.FreeBytes < 0 {
		t.Fatalf("空间回收口径异常: %+v", res.DB)
	}
}
