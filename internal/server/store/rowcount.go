package store

import (
	"time"
)

// 状态页「明细行数 / 归档桶数」的精确统计与缓存（2026-12-25 用户指定「要实际
// 行数，不要累计写入量」）。此前取 MAX(rowid) 当近似值：rowid 删除后不复用，
// 清理过期数据、停用机器都不会让它下降——线上显示 3521 万时真实明细只有约
// 225 万（归档显示 115 万对约 39 万）。
//
// COUNT(*) 走时间索引覆盖扫描不碰表，但百万行级冷盘仍是数十秒量级，不能挂在
// 30s 一轮的状态接口上：由清理循环（每小时 + 启动）与手动清理后的后台协程
// 调 RefreshRowCounts 刷新，状态接口只读 RowCounts 缓存。

// RowCounts 行数缓存快照。
type RowCounts struct {
	Detail   int64 // metrics 明细行数（近 7 天 10s 采样，每条采样一行）
	Archive  int64 // metrics_archive 归档桶数（5 分钟均值）
	At       int64 // 最近一次统计完成的时刻（unix 秒）；0 = 启动后尚未统计完成
	Counting bool  // 正在统计
}

// RefreshRowCounts 精确统计明细/归档行数并刷新缓存。统计串行（清理循环与手动
// 清理同时触发时排队各算一次）；失败保留上一次的值不动。
func (s *Store) RefreshRowCounts() error {
	s.rowCountMu.Lock()
	defer s.rowCountMu.Unlock()
	s.rowCountLock.Lock()
	s.rowCount.Counting = true
	s.rowCountLock.Unlock()

	var detail, archive int64
	err := s.db.QueryRow(`SELECT COUNT(*) FROM metrics`).Scan(&detail)
	if err == nil {
		err = s.db.QueryRow(`SELECT COUNT(*) FROM metrics_archive`).Scan(&archive)
	}

	s.rowCountLock.Lock()
	defer s.rowCountLock.Unlock()
	s.rowCount.Counting = false
	if err == nil {
		s.rowCount.Detail, s.rowCount.Archive, s.rowCount.At = detail, archive, time.Now().Unix()
	}
	return err
}

// RowCounts 取行数缓存快照（O(1)，状态接口每次轮询调用）。
func (s *Store) RowCounts() RowCounts {
	s.rowCountLock.RLock()
	defer s.rowCountLock.RUnlock()
	return s.rowCount
}
