package store

import (
	"fmt"
	"log"
	"time"
)

// 数据库空间回收（2026-12-27）。
//
// 背景：store.Open 一直在执行 `PRAGMA auto_vacuum=INCREMENTAL`，但 SQLite 的
// auto_vacuum 只能在库为空（建任何表之前）或紧跟整库 VACUUM 时才能从 NONE 切换
// 过来。存量库执行这句 PRAGMA **静默无效**（读回仍是 0）——于是每小时清理循环
// 里的 `PRAGMA incremental_vacuum` 自上线起一直是空操作：过期数据删了，页只是
// 进 freelist 等复用，文件从不缩小。线上实况（2026-12-27）：停用 33 台后明细
// 272 万行 → 73 万行，库文件仍 2.3 GB。
//
// 修法：启动期读一次 PRAGMA auto_vacuum，不是 2（INCREMENTAL）就 SET 后紧跟
// 整库 VACUUM 完成一次性转换；已是 2 则零开销跳过。整库 VACUUM 在数 GB 的库上
// 是分钟级且期间独占库，故只放在启动期（端口尚未监听、升级自检窗口内）做一次。

// autoVacIncremental PRAGMA auto_vacuum 的「增量回收」取值（NONE=0/FULL=1/INCREMENTAL=2）。
const autoVacIncremental = 2

// vacuumLog 模块日志前缀。
const vacuumLog = "[数据库空间回收] "

// ensureAutoVacuum 保证 auto_vacuum=INCREMENTAL 真正生效。
//
// 失败**不中止启动**（调用方只记日志）：这只关乎空间回收，不影响数据正确性。
// 整库 VACUUM 需要约一个库大小的临时磁盘，机器盘紧时 SQLite 报 SQLITE_FULL
// ——此时带着旧模式起来（数据照常读写，只是文件暂不缩小），下次启动有余量再转。
// 每次启动都会重试，直到成功一次为止（成功后读回 2 即零开销跳过）。
func (s *Store) ensureAutoVacuum() error {
	mode, err := s.autoVacuumMode()
	if err != nil {
		return err
	}
	if mode == autoVacIncremental {
		return nil // 已生效，启动零开销
	}
	free, total := s.pageStats()
	log.Printf("%sauto_vacuum=%d（未启用增量回收），开始一次性转换：整库重写，期间数据库独占；当前 %d 页 / 空闲 %d 页（本机 SSD 实测约 1 GB/3 秒，冷盘数倍）",
		vacuumLog, mode, total, free)
	t0 := time.Now()
	if _, err := s.db.Exec(`PRAGMA auto_vacuum = INCREMENTAL`); err != nil {
		return fmt.Errorf("设置 auto_vacuum: %w", err)
	}
	if _, err := s.db.Exec(`VACUUM`); err != nil {
		return fmt.Errorf("整库 VACUUM: %w", err)
	}
	if mode, err = s.autoVacuumMode(); err != nil {
		return err
	}
	if mode != autoVacIncremental {
		return fmt.Errorf("转换后 auto_vacuum=%d，仍不是增量回收模式", mode)
	}
	free, total = s.pageStats()
	log.Printf("%s转换完成（耗时 %s）：已启用增量回收，当前 %d 页 / 空闲 %d 页",
		vacuumLog, time.Since(t0).Round(time.Second), total, free)
	return nil
}

// autoVacuumMode 读 PRAGMA auto_vacuum 当前取值。
func (s *Store) autoVacuumMode() (int, error) {
	var mode int
	if err := s.db.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		return 0, fmt.Errorf("读取 auto_vacuum: %w", err)
	}
	return mode, nil
}

// pageStats 库内总页数与空闲页数（查询失败回 0）。
func (s *Store) pageStats() (free, total int) {
	_ = s.db.QueryRow(`PRAGMA page_count`).Scan(&total)
	_ = s.db.QueryRow(`PRAGMA freelist_count`).Scan(&free)
	return
}

// SpaceStats 状态页「数据库」块的空间口径。
type SpaceStats struct {
	AutoVacuum bool  // auto_vacuum=INCREMENTAL 是否生效（false = 增量回收不工作，库文件只增不减）
	FreePages  int   // freelist 页数：已删数据占着、等待回收或复用的页
	FreeBytes  int64 // FreePages × PageSize
	TotalPages int   // 库内总页数
	PageSize   int   // 字节
}

// SpaceStats 取空间口径（都是 O(1) 的 PRAGMA，状态接口每次轮询可调）。
func (s *Store) SpaceStats() SpaceStats {
	var st SpaceStats
	mode, err := s.autoVacuumMode()
	st.AutoVacuum = err == nil && mode == autoVacIncremental
	st.FreePages, st.TotalPages = s.pageStats()
	_ = s.db.QueryRow(`PRAGMA page_size`).Scan(&st.PageSize)
	st.FreeBytes = int64(st.FreePages) * int64(st.PageSize)
	return st
}
