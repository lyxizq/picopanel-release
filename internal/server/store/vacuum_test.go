package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// TestAutoVacuumEffective 建库即启用增量回收：store.Open 建出的新库
// auto_vacuum 必须读回 2，之后删数据 + Vacuum 文件真的缩小。
//
// 回归背景（2026-12-27）：PRAGMA auto_vacuum=INCREMENTAL 对非空库静默无效
// （读回仍 0）。老代码只执行这一句、从不复核，于是每小时的
// incremental_vacuum 自上线起全是空操作，过期数据删了文件从不缩小。
func TestAutoVacuumEffective(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vac.db")
	s := openTestStoreAt(t, path)
	defer s.Close()

	st := s.SpaceStats()
	if !st.AutoVacuum {
		t.Fatalf("新建库应处于增量回收模式: %+v", st)
	}
	if st.PageSize <= 0 || st.TotalPages <= 0 {
		t.Fatalf("页口径异常: %+v", st)
	}

	// 写足量明细让文件明显长大（须远超建库时几十张系统表的体积，否则删除
	// 后释放的页留在文件中段、文件大小看不出变化），再删掉：页数应随 Vacuum
	// 下降、文件缩小
	a, err := s.CreateServer("A", "10.0.0.1:19100", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	insertRows(t, s, a.ID, 1700000100, 30000)
	grown, pagesBefore := fileSize(t, path), s.SpaceStats().TotalPages
	if grown < 2*1024*1024 {
		t.Fatalf("写入 3 万行后文件应明显增长: %d", grown)
	}
	if _, err := s.DeleteMetricsBefore(1<<40, 5000); err != nil {
		t.Fatal(err)
	}
	if st := s.SpaceStats(); st.FreePages < 100 {
		t.Fatalf("删除后应有大量空闲页: %+v", st)
	}
	freed, err := s.Vacuum()
	if err != nil {
		t.Fatal(err)
	}
	if freed <= 0 {
		t.Fatalf("Vacuum 应收回空间: freed=%d", freed)
	}
	after := s.SpaceStats()
	// 回收的口径是页数：WAL 模式下主文件的物理截断发生在 checkpoint 时，
	// Vacuum 末尾已尽力 checkpoint，这里要求页数下降且文件不再增长
	if after.TotalPages >= pagesBefore {
		t.Fatalf("页数应下降: 前 %d 后 %d", pagesBefore, after.TotalPages)
	}
	if after.FreePages != 0 {
		t.Fatalf("3 万行远低于单轮上限，空闲页应清零: %+v", after)
	}
	if size := fileSize(t, path); size >= grown {
		t.Fatalf("文件应缩小: 前 %d 后 %d", grown, size)
	}
}

// TestAutoVacuumConvertLegacy 存量库一次性转换：造一个 auto_vacuum=0
// 且已有数据的库（老版本建的、从未生效过），用 store.Open 打开后应被转成
// 增量回收模式，且原有数据完好。
func TestAutoVacuumConvertLegacy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	// 造存量形态：跳过 auto_vacuum 那句 PRAGMA 直接建库写数据——此后再 SET
	// 也无效（SQLite 只允许在空库或紧跟 VACUUM 时切换）。
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE keep_me (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	pad := make([]byte, 400)
	for i := 0; i < 2000; i++ {
		if _, err := tx.Exec(`INSERT INTO keep_me (v) VALUES (?)`, string(pad)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var mode int
	if err := db.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != 0 {
		t.Fatalf("前置条件：造出的库应处于非增量模式，实际 %d", mode)
	}
	db.Close()

	// 用 store.Open 打开：应在此完成一次性转换
	s, err := OpenWithKey(path, filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if st := s.SpaceStats(); !st.AutoVacuum {
		t.Fatalf("存量库打开后应已转成增量回收模式: %+v", st)
	}
	// 数据完好
	var n int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM keep_me`).Scan(&n); err != nil || n != 2000 {
		t.Fatalf("转换不应丢数据: n=%d err=%v", n, err)
	}
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

func openTestStoreAt(t *testing.T, path string) *Store {
	t.Helper()
	s, err := OpenWithKey(path, filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatalf("打开测试库: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
