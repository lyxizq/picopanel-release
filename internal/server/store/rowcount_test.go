package store

import "testing"

// TestRowCountsExact 状态页行数=真实行数。旧实现取 MAX(rowid)：归档删除明细后
// rowid 不复用、数值不降（线上显示 3521 万、真实 225 万的由来），这里锁定
// COUNT(*) 缓存随删除下降、随归档增长。
func TestRowCountsExact(t *testing.T) {
	s := openTestStore(t)
	a, err := s.CreateServer("A", "10.0.0.1:19100", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	// 未统计：At=0（状态页显示「统计中」），不能当成 0 行
	if rc := s.RowCounts(); rc.At != 0 || rc.Counting {
		t.Fatalf("初始应为未统计态: %+v", rc)
	}

	const t0 int64 = 1700000100 // 已是 300 的倍数
	insertRows(t, s, a.ID, t0, 8)
	if err := s.RefreshRowCounts(); err != nil {
		t.Fatal(err)
	}
	if rc := s.RowCounts(); rc.Detail != 8 || rc.Archive != 0 || rc.At == 0 || rc.Counting {
		t.Fatalf("明细应为 8 行: %+v", rc)
	}

	// 归档 [t0, t0+3600)：8 行 → 1 桶，明细删除
	if _, err := s.ArchiveBefore(t0 + 3600); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshRowCounts(); err != nil {
		t.Fatal(err)
	}
	if rc := s.RowCounts(); rc.Detail != 0 || rc.Archive != 1 || rc.Counting {
		t.Fatalf("归档后明细应清零、归档 1 桶: %+v", rc)
	}
}
