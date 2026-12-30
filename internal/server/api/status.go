package api

import (
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"

	"lz-monitor/internal/server/store"
)

// StatusHandler 服务端自监控：只读展示运行时信息、数据库规模与监控概况，
// 不新增任何采集埋点（采集路径零改动）。
type StatusHandler struct {
	st           *store.Store
	dbPath       string
	version      string
	startedAt    time.Time
	offlineAfter int64 // 离线判定秒数（与 /servers、/stats 同口径）
}

// Get 返回自监控信息（运行 / 数据库 / 监控概况三块）。
func (h *StatusHandler) Get(c *gin.Context) {
	now := time.Now()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	// 服务端更新时间：可执行文件落盘时间（更新重启 / 在线更新替换文件时刷新），
	// 取不到时回落进程启动时间
	updatedAt := h.startedAt.Unix()
	if exe, err := os.Executable(); err == nil {
		if fi, err := os.Stat(exe); err == nil {
			updatedAt = fi.ModTime().Unix()
		}
	}

	// 数据库文件：主文件 + WAL（WAL 未 checkpoint 时单独占空间）
	var dbSize, walSize int64
	if h.dbPath != "" {
		if fi, err := os.Stat(h.dbPath); err == nil {
			dbSize = fi.Size()
		}
		if fi, err := os.Stat(h.dbPath + "-wal"); err == nil {
			walSize = fi.Size()
		}
	}
	// 行数走清理循环维护的精确统计缓存（COUNT(*) 冷盘数十秒，不在轮询里现算）
	rc := h.st.RowCounts()
	sp := h.st.SpaceStats()
	retention, _ := h.st.RetentionDays()

	// 监控概况：模式计数 / 在线状态 / 告警统计全部来自既有查询
	//（轻量行：状态页 30s 轮询，只数模式与在线，不解密任何敏感字段）
	servers, _ := h.st.ListServerLites(false)
	modeCount := map[string]int{}
	online, offline, disabled := 0, 0, 0
	for _, srv := range servers {
		modeCount[srv.CollectMode]++
		if !srv.Enabled {
			disabled++
		} else if srv.LastReportAt > 0 && now.Unix()-srv.LastReportAt <= h.offlineAfter {
			online++
		} else {
			offline++
		}
	}
	firing := 0
	if m, err := h.st.FiringCountByServer(); err == nil {
		for _, n := range m {
			firing += n
		}
	}
	rules, _ := h.st.ListRules()
	_, alertTotal, _ := h.st.ListAlerts("all", 0, 1, 1)
	logins, _ := h.st.ListLoginLog()

	c.JSON(http.StatusOK, gin.H{
		"runtime": gin.H{
			"version":    h.version,
			"go_version": runtime.Version(),
			"uptime":     int64(now.Sub(h.startedAt).Seconds()),
			"goroutines": runtime.NumGoroutine(),
			"mem_alloc":  ms.Alloc, // 堆上活跃字节
			"mem_sys":    ms.Sys,   // 从 OS 拿到的总字节
			"os":         runtime.GOOS + "/" + runtime.GOARCH,
			"now":        now.Unix(),
			"updated_at": updatedAt,
		},
		"db": gin.H{
			"size":            dbSize,
			"wal_size":        walSize,
			"rows":            rc.Detail,  // metrics 明细真实行数（近 7 天 10s 采样）
			"archive_rows":    rc.Archive, // 10 分钟归档桶数（7 天外降采样）
			"rows_counted_at": rc.At,      // 行数统计时刻；0 = 启动后尚未统计完成
			"rows_counting":   rc.Counting,
			// 空间回收口径：auto_vacuum=false 表示增量回收未生效（库文件只增不
			// 减）；free_bytes 是已删数据占着、待回收的页
			"vacuum_ok":   sp.AutoVacuum,
			"free_bytes":  sp.FreeBytes,
			"page_size":   sp.PageSize,
			"total_pages": sp.TotalPages,
			"retention":   retention,
		},
		"overview": gin.H{
			"servers":     len(servers),
			"online":      online,
			"offline":     offline,
			"disabled":    disabled,
			"mode_count":  modeCount,
			"rules":       len(rules),
			"firing":      firing,
			"alert_total": alertTotal,
		},
		"logins": logins, // 登录日志（最近 20 条，新→旧）
	})
}
