package store

import (
	"strings"
	"testing"
	"time"
)

// TestFinanceDeposits 定存收窄版（2026-12-01）：CRUD、校验规整、利息/本息单利
// 现算、到期日自动推算、改期重置提醒标记、调度取数与打标、结清出窗、统计口径。
func TestFinanceDeposits(t *testing.T) {
	s := openTestStore(t)

	// ---- CRUD：名必填、到期日留空自动推算、利息本息现算、存款人姓名 ----
	start := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	d := &FinanceDeposit{Name: " 招行三年定 ", Depositor: " 张三 ", Principal: 50000, Rate: 3.25, TermMonths: 36, StartDate: start}
	if err := s.CreateFinanceDeposit(d); err != nil {
		t.Fatalf("建定存失败: %v", err)
	}
	if d.ID == 0 || d.Name != "招行三年定" || d.Depositor != "张三" {
		t.Fatalf("建定存回填异常: %+v", d)
	}
	wantMaturity, _ := time.ParseInLocation("2006-01-02", start, time.Local)
	if d.MaturityDate != wantMaturity.AddDate(0, 36, 0).Format("2006-01-02") {
		t.Fatalf("到期日应按起始+存期推算: %q", d.MaturityDate)
	}
	if err := s.CreateFinanceDeposit(&FinanceDeposit{Name: "存款人超长", Depositor: strings.Repeat("张", 51), Principal: 100, TermMonths: 12, StartDate: start}); err == nil {
		t.Fatal("存款人姓名超 50 字应拒绝")
	}
	// 中文按字数非字节数校验（20 字 = 60 字节应通过）；3 位小数利率保留不截断
	dUtf := &FinanceDeposit{Name: strings.Repeat("招", 20), Depositor: strings.Repeat("张", 20), DepositType: strings.Repeat("定", 20),
		Principal: 100000, Rate: 1.925, TermMonths: 12, StartDate: start}
	if err := s.CreateFinanceDeposit(dUtf); err != nil {
		t.Fatalf("20 汉字/3 位利率应通过: %v", err)
	}
	if dUtf.Rate != 1.925 || dUtf.Interest != 1925 {
		t.Fatalf("3 位利率应保留: rate=%v interest=%v", dUtf.Rate, dUtf.Interest)
	}
	if err := s.DeleteFinanceDeposit(dUtf.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SettleFinanceDeposit(999999); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("结清不存在 ID 应报不存在: %v", err)
	}

	// ---- 存款方式/类型：方式白名单规整、类型自由字符串截长 ----
	dm := &FinanceDeposit{Name: "电子渠道", DepositMethod: "bogus", DepositType: " 国债 ", Principal: 100, TermMonths: 12, StartDate: start}
	if err := s.CreateFinanceDeposit(dm); err != nil {
		t.Fatalf("建方式/类型样例失败: %v", err)
	}
	if dm.DepositMethod != "" || dm.DepositType != "国债" {
		t.Fatalf("方式应规整为空、类型应 trim: %q/%q", dm.DepositMethod, dm.DepositType)
	}
	dm.DepositMethod = "paper"
	dm.DepositType = strings.Repeat("类", 51)
	if err := s.UpdateFinanceDeposit(dm); err == nil {
		t.Fatal("类型超 50 字应拒绝")
	}
	dm.DepositType = "大额存单"
	if err := s.UpdateFinanceDeposit(dm); err != nil {
		t.Fatalf("编辑失败: %v", err)
	}
	dmGot, err := s.GetFinanceDeposit(dm.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dmGot.DepositMethod != "paper" || dmGot.DepositType != "大额存单" {
		t.Fatalf("方式/类型未落库: %q/%q", dmGot.DepositMethod, dmGot.DepositType)
	}

	// ---- 存款类型清单：内置四类 + 手动追加去重 + settings 持久化 ----
	types, err := s.FinanceDepositTypes()
	if err != nil {
		t.Fatal(err)
	}
	if len(types) != 4 || types[0] != "定期" || types[3] != "其他" {
		t.Fatalf("内置清单异常: %v", types)
	}
	types, err = s.AddFinanceDepositType(" 大额存单 ")
	if err != nil {
		t.Fatalf("追加类型失败: %v", err)
	}
	if len(types) != 5 || types[4] != "大额存单" {
		t.Fatalf("追加后清单异常: %v", types)
	}
	if types, _ = s.AddFinanceDepositType("大额存单"); len(types) != 5 {
		t.Fatal("重复追加应去重")
	}
	if types, _ = s.AddFinanceDepositType("定期"); len(types) != 5 {
		t.Fatal("与内置重名应忽略")
	}
	// 重读清单：settings 持久化生效
	types2, err := s.FinanceDepositTypes()
	if err != nil || len(types2) != 5 {
		t.Fatalf("清单应持久化: %v err=%v", types2, err)
	}
	if _, err := s.AddFinanceDepositType("  "); err == nil {
		t.Fatal("空名应拒绝")
	}
	if d.Interest != 4875 { // 50000 × 3.25% × 3
		t.Fatalf("利息现算异常: %v", d.Interest)
	}
	if d.MaturityValue != 54875 {
		t.Fatalf("本息现算异常: %v", d.MaturityValue)
	}
	if err := s.CreateFinanceDeposit(&FinanceDeposit{Name: "", Principal: 100, TermMonths: 12, StartDate: start}); err == nil {
		t.Fatal("空名称应拒绝")
	}
	if err := s.CreateFinanceDeposit(&FinanceDeposit{Name: "零本金", Principal: 0, TermMonths: 12, StartDate: start}); err == nil {
		t.Fatal("零本金应拒绝")
	}
	if err := s.CreateFinanceDeposit(&FinanceDeposit{Name: "坏日期", Principal: 100, TermMonths: 12, StartDate: "2026/01/01"}); err == nil {
		t.Fatal("非法起息日应拒绝")
	}

	// ---- 编辑：改到期日重置 10 日提醒标记 ----
	now := time.Now().Unix()
	if err := s.MarkFinanceDepositNotified(d.ID, now); err != nil {
		t.Fatal(err)
	}
	d.MaturityDate = time.Now().AddDate(0, 0, 5).Format("2006-01-02") // 改期进 10 日窗
	if err := s.UpdateFinanceDeposit(d); err != nil {
		t.Fatalf("改期失败: %v", err)
	}
	cur, _ := s.GetFinanceDeposit(d.ID)
	if cur.Notify10dAt != nil {
		t.Fatal("改到期日应重置提醒标记")
	}

	// ---- 调度取数与打标：进窗/出窗 ----
	due, err := s.DueFinanceDeposits(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].ID != d.ID {
		t.Fatalf("5 天后到期应进 10 日窗: %d", len(due))
	}
	if err := s.MarkFinanceDepositNotified(d.ID, now); err != nil {
		t.Fatal(err)
	}
	if due, _ = s.DueFinanceDeposits(10); len(due) != 0 {
		t.Fatal("打标后应出窗")
	}
	// 11 天后到期不进窗
	d2 := &FinanceDeposit{Name: "明年到期", Principal: 10000, Rate: 2, TermMonths: 12,
		StartDate: start, MaturityDate: time.Now().AddDate(0, 0, 11).Format("2006-01-02")}
	if err := s.CreateFinanceDeposit(d2); err != nil {
		t.Fatalf("建第二笔失败: %v", err)
	}
	if due, _ = s.DueFinanceDeposits(10); len(due) != 0 {
		t.Fatal("11 天后到期不应进 10 日窗")
	}

	// ---- 结清：置 settled、重复拒绝、出窗静默 ----
	d3 := &FinanceDeposit{Name: "逾期的", Principal: 30000, Rate: 2, TermMonths: 12,
		StartDate: start, MaturityDate: time.Now().AddDate(0, 0, -2).Format("2006-01-02")}
	if err := s.CreateFinanceDeposit(d3); err != nil {
		t.Fatal(err)
	}
	due, _ = s.DueFinanceDeposits(10) // 逾期未结清进窗（补推语义）
	if len(due) != 1 || due[0].ID != d3.ID {
		t.Fatalf("逾期未结清应进窗: %d", len(due))
	}
	if !due[0].Matured || due[0].RemainingDays != -2 {
		t.Fatalf("逾期现算异常: matured=%v days=%d", due[0].Matured, due[0].RemainingDays)
	}
	if err := s.SettleFinanceDeposit(d3.ID); err != nil {
		t.Fatalf("结清失败: %v", err)
	}
	if err := s.SettleFinanceDeposit(d3.ID); err == nil {
		t.Fatal("重复结清应拒绝")
	}
	cur, _ = s.GetFinanceDeposit(d3.ID)
	if cur.Status != "settled" || cur.SettledAt == 0 {
		t.Fatalf("结清状态异常: %+v", cur)
	}
	if due, _ = s.DueFinanceDeposits(10); len(due) != 0 {
		t.Fatal("结清后应出窗静默")
	}

	// ---- 统计口径 ----
	stats, err := s.FinanceDepositStats()
	if err != nil {
		t.Fatal(err)
	}
	// active: d(50000,息4875) + d2(10000,息200) + dm(100,息0)；settled: d3
	if stats.ActiveCount != 3 || stats.ActivePrincipal != 60100 || stats.SettledCount != 1 {
		t.Fatalf("统计口径异常: %+v", stats)
	}
	if stats.ActiveInterest != 5075 {
		t.Fatalf("在存利息合计异常: %v", stats.ActiveInterest)
	}
	if stats.DueSoon != 1 { // d 5 天后进窗；d2 11 天后不进；d3 已结清不计
		t.Fatalf("10 天内到期口径异常: %d", stats.DueSoon)
	}

	// ---- 统计图三维度（在存口径，合计降序；d3 已结清不入组）----
	bd, err := s.FinanceBreakdown()
	if err != nil {
		t.Fatal(err)
	}
	// 存款人：张三=50000（d）；未填=10100（d2 10000 + dm 100）
	if len(bd.ByDepositor) != 2 || bd.ByDepositor[0].Name != "张三" || bd.ByDepositor[0].Total != 50000 ||
		bd.ByDepositor[1].Name != "" || bd.ByDepositor[1].Total != 10100 || bd.ByDepositor[1].Count != 2 {
		t.Fatalf("按存款人聚合异常: %+v", bd.ByDepositor)
	}
	// 类型：未填=60000（d+d2）、大额存单=100（dm）
	if len(bd.ByType) != 2 || bd.ByType[0].Name != "" || bd.ByType[0].Total != 60000 ||
		bd.ByType[1].Name != "大额存单" || bd.ByType[1].Total != 100 {
		t.Fatalf("按类型聚合异常: %+v", bd.ByType)
	}
	// 方式：未填=60000、paper=100
	if len(bd.ByMethod) != 2 || bd.ByMethod[0].Name != "" || bd.ByMethod[1].Name != "paper" || bd.ByMethod[1].Total != 100 {
		t.Fatalf("按方式聚合异常: %+v", bd.ByMethod)
	}

	// ---- 删除 ----
	if err := s.DeleteFinanceDeposit(d2.ID); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if _, err := s.GetFinanceDeposit(d2.ID); err == nil {
		t.Fatal("删除后应不存在")
	}
}

// TestFinanceMigrationFromV1 首版三表形态收窄迁移（2026-12-01 同日收窄，首版包
// 仅本机存活数小时）：老列（account_id/notify_7d_at/maturity_notify_at）迁移、
// 终态归一 settled、账户/快照两表 DROP、定存行保留。
func TestFinanceMigrationFromV1(t *testing.T) {
	s := openTestStore(t)
	db := s.db

	// 造首版老表（新 DDL 的 CREATE IF NOT EXISTS 不生效，迁移负责收窄）
	for _, q := range []string{
		`DROP TABLE IF EXISTS finance_deposits`,
		`CREATE TABLE finance_deposits (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			account_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			principal REAL NOT NULL DEFAULT 0,
			rate REAL NOT NULL DEFAULT 0,
			term_months INTEGER NOT NULL DEFAULT 12,
			start_date TEXT NOT NULL,
			maturity_date TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			notify_7d_at INTEGER,
			maturity_notify_at INTEGER,
			notes TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL)`,
		`CREATE INDEX idx_finance_deposits_account ON finance_deposits(account_id)`,
		`CREATE TABLE finance_accounts (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE finance_snapshots (id INTEGER PRIMARY KEY, account_id INTEGER, date TEXT, balance REAL)`,
		`INSERT INTO finance_deposits (account_id, name, principal, rate, term_months, start_date, maturity_date, status, notify_7d_at, maturity_notify_at, notes, created_at, updated_at)
			VALUES (7, '老定存', 10000, 2, 12, '2026-01-01', '2027-01-01', 'matured', 1, 1, '', 1, 2)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("造老表失败: %v", err)
		}
	}
	if err := migrateFinanceSchema(db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}

	// 账户/快照两表已清；老行保留且收窄到位
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('finance_accounts','finance_snapshots')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("收窄表应已 DROP: n=%d err=%v", n, err)
	}
	d, err := s.GetFinanceDeposit(1)
	if err != nil {
		t.Fatalf("老行应保留: %v", err)
	}
	if d.Name != "老定存" || d.Status != "settled" || d.SettledAt != 2 || d.Depositor != "" {
		t.Fatalf("老行终态应归一 settled 且补 depositor 空列: %+v", d)
	}
	if d.Interest != 200 || d.MaturityValue != 10200 {
		t.Fatalf("老行利息现算异常: %v/%v", d.Interest, d.MaturityValue)
	}

	// 迁移后表可用：新写入与调度取数正常
	nd := &FinanceDeposit{Name: "新定存", Principal: 5000, Rate: 3, TermMonths: 6,
		StartDate: "2026-06-01", MaturityDate: time.Now().AddDate(0, 0, 3).Format("2006-01-02")}
	if err := s.CreateFinanceDeposit(nd); err != nil {
		t.Fatalf("迁移后写入失败: %v", err)
	}
	if due, _ := s.DueFinanceDeposits(10); len(due) != 1 || due[0].ID != nd.ID {
		t.Fatalf("迁移后调度取数异常: %d", len(due))
	}
	// 幂等：再跑一遍不报错
	if err := migrateFinanceSchema(db); err != nil {
		t.Fatalf("重复迁移应幂等: %v", err)
	}
}
