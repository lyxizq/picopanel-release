package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// 资产管理（2026-12-01 定存收窄版）：只管定期存款台账——银行/名称 + 金额 + 存期
// + 年利率，到期利息与到期本息**单利现算不落库**，到期前 10 日推送提醒
// （notify_10d_at 打标、改到期日重置、结清出窗静默），「结清」置 settled 留档。
// 首版同日的账户/快照/图表链路按用户口径拆除：finance_accounts /
// finance_snapshots 两表随启动迁移幂等 DROP，deposits 老列
// （account_id/notify_7d_at/maturity_notify_at）在 migrateFinanceSchema 收窄
// （首版包仅在本机存活数小时，迁移只为保住期间录入的定存行）。
const financeDepositsDDL = `CREATE TABLE IF NOT EXISTS finance_deposits (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  name           TEXT    NOT NULL, -- 银行/产品名称（如 招行三年定）
  depositor      TEXT    NOT NULL DEFAULT '', -- 存款人姓名（选填，家庭成员口径）
  deposit_method TEXT    NOT NULL DEFAULT '', -- 存款方式：online 线上 / paper 纸质（空=未填）
  deposit_type   TEXT    NOT NULL DEFAULT '', -- 存款类型（自由字符串：定期/国债/安享赢/其他 + 手动追加，清单存 settings 键 finance_deposit_types）
  principal      REAL    NOT NULL DEFAULT 0, -- 本金（元）
  rate           REAL    NOT NULL DEFAULT 0, -- 年利率 %
  term_months    INTEGER NOT NULL DEFAULT 12, -- 存期（月）
  start_date     TEXT    NOT NULL, -- 起息日 YYYY-MM-DD
  maturity_date  TEXT    NOT NULL, -- 到期日 YYYY-MM-DD（留空=起始+期限自动推算）
  status         TEXT    NOT NULL DEFAULT 'active', -- active 在存 / settled 已结清
  settled_at     INTEGER NOT NULL DEFAULT 0, -- 结清时刻（active 恒 0）
  notify_10d_at  INTEGER, -- 前 10 日提醒已发标记；改到期日重置
  notes          TEXT    NOT NULL DEFAULT '',
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_finance_deposits_maturity ON finance_deposits(maturity_date);`

// financeDepositTypeKey 存款类型自定义清单 settings 键（JSON 数组，只存用户手动
// 追加的部分；返回值 = 内置四类 + 自定义，去重保序）。
const financeDepositTypeKey = "finance_deposit_types"

// financeDefaultDepositTypes 内置存款类型（2026-12-01 用户指定）。
var financeDefaultDepositTypes = []string{"定期", "国债", "安享赢", "其他"}

// migrateFinanceSchema 存量收窄迁移（幂等）：首版三表形态 → 定存单表。
// SQLite 驱动 modernc ≥3.35，支持 DROP/RENAME COLUMN；索引先显式删再删列稳妥。
func migrateFinanceSchema(db *sql.DB) error {
	for _, tbl := range []string{"finance_accounts", "finance_snapshots"} {
		if _, err := db.Exec(`DROP TABLE IF EXISTS ` + tbl); err != nil {
			return fmt.Errorf("删除收窄遗留表 %s: %w", tbl, err)
		}
	}
	if hasColumn(db, "finance_deposits", "account_id") {
		if _, err := db.Exec(`DROP INDEX IF EXISTS idx_finance_deposits_account`); err != nil {
			return err
		}
		if _, err := db.Exec(`ALTER TABLE finance_deposits DROP COLUMN account_id`); err != nil {
			return fmt.Errorf("删除收窄列 finance_deposits.account_id: %w", err)
		}
	}
	if hasColumn(db, "finance_deposits", "notify_7d_at") {
		if hasColumn(db, "finance_deposits", "notify_10d_at") {
			if _, err := db.Exec(`ALTER TABLE finance_deposits DROP COLUMN notify_7d_at`); err != nil {
				return err
			}
		} else if _, err := db.Exec(`ALTER TABLE finance_deposits RENAME COLUMN notify_7d_at TO notify_10d_at`); err != nil {
			return fmt.Errorf("改名提醒标记列 notify_7d_at→notify_10d_at: %w", err)
		}
	} else if !hasColumn(db, "finance_deposits", "notify_10d_at") {
		if _, err := db.Exec(`ALTER TABLE finance_deposits ADD COLUMN notify_10d_at INTEGER`); err != nil {
			return err
		}
	}
	if hasColumn(db, "finance_deposits", "maturity_notify_at") {
		if _, err := db.Exec(`ALTER TABLE finance_deposits DROP COLUMN maturity_notify_at`); err != nil {
			return fmt.Errorf("删除收窄列 finance_deposits.maturity_notify_at: %w", err)
		}
	}
	if !hasColumn(db, "finance_deposits", "settled_at") {
		if _, err := db.Exec(`ALTER TABLE finance_deposits ADD COLUMN settled_at INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	// 存款人姓名（2026-12-01 用户追加）：老表补列
	if !hasColumn(db, "finance_deposits", "depositor") {
		if _, err := db.Exec(`ALTER TABLE finance_deposits ADD COLUMN depositor TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("补列 finance_deposits.depositor: %w", err)
		}
	}
	// 存款方式/存款类型（2026-12-03 用户追加）：老表补列
	for _, col := range []string{"deposit_method", "deposit_type"} {
		if !hasColumn(db, "finance_deposits", col) {
			if _, err := db.Exec(`ALTER TABLE finance_deposits ADD COLUMN ` + col + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return fmt.Errorf("补列 finance_deposits.%s: %w", col, err)
			}
		}
	}
	// 旧终态归一为 settled（提前支取/到期结清在收窄口径下同为「已结清」）
	if _, err := db.Exec(`UPDATE finance_deposits SET status = 'settled',
		settled_at = CASE WHEN settled_at = 0 THEN updated_at ELSE settled_at END
		WHERE status IN ('matured', 'withdrawn')`); err != nil {
		return fmt.Errorf("归一结清状态: %w", err)
	}
	return nil
}

// FinanceDeposit 一条定期存款。Interest/MaturityValue/RemainingDays/Matured 为
// 查询现算展示字段（利息=单利 本金×年利率×存期/12；本息=本金+利息；
// RemainingDays 负=已过到期天数）。
type FinanceDeposit struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Depositor     string  `json:"depositor"`      // 存款人姓名（选填）
	DepositMethod string  `json:"deposit_method"` // online 线上 / paper 纸质（空=未填）
	DepositType   string  `json:"deposit_type"`   // 存款类型（自由字符串）
	Principal     float64 `json:"principal"`
	Rate          float64 `json:"rate"`
	TermMonths    int     `json:"term_months"`
	StartDate     string  `json:"start_date"`
	MaturityDate  string  `json:"maturity_date"`
	Status        string  `json:"status"` // active 在存 / settled 已结清
	SettledAt     int64   `json:"settled_at"`
	Notify10dAt   *int64  `json:"-"`
	Notes         string  `json:"notes"`
	CreatedAt     int64   `json:"created_at"`
	UpdatedAt     int64   `json:"updated_at"`
	// 现算展示字段
	Interest      float64 `json:"interest"`       // 到期利息（单利，不落库）
	MaturityValue float64 `json:"maturity_value"` // 到期本息 = 本金 + 利息
	RemainingDays int     `json:"remaining_days"`
	Matured       bool    `json:"matured"` // 已过到期日未结清（界面标红）
}

// round2 金额四舍五入到分；round3 利率保留 3 位小数（与前端 precision=3 对齐）。
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// depositInterest 到期利息：单利 principal × rate/100 × term/12。
func depositInterest(d *FinanceDeposit) float64 {
	return round2(d.Principal * d.Rate / 100 * float64(d.TermMonths) / 12)
}

// financeDepositRemaining 剩余天数（到期日 − 今天，纯自然日差，免 DST/时区偏移影响；负=已过期）。
func financeDepositRemaining(maturityDate string, now time.Time) int {
	m, err := time.Parse("2006-01-02", maturityDate)
	if err != nil {
		return 0
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return int(m.Sub(today) / (24 * time.Hour))
}

// financeDepositCols 列清单（List/Get/Due 三处共用，列序与 scanFinanceDeposit 对齐）。
const financeDepositCols = `id, name, depositor, deposit_method, deposit_type, principal, rate, term_months,
	start_date, maturity_date, status, settled_at, notify_10d_at,
	notes, created_at, updated_at`

func scanFinanceDeposit(scan func(...any) error) (*FinanceDeposit, error) {
	var d FinanceDeposit
	if err := scan(&d.ID, &d.Name, &d.Depositor, &d.DepositMethod, &d.DepositType, &d.Principal, &d.Rate, &d.TermMonths,
		&d.StartDate, &d.MaturityDate, &d.Status, &d.SettledAt, &d.Notify10dAt,
		&d.Notes, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return nil, err
	}
	d.Interest = depositInterest(&d)
	d.MaturityValue = round2(d.Principal + d.Interest)
	d.RemainingDays = financeDepositRemaining(d.MaturityDate, time.Now())
	d.Matured = d.Status == "active" && d.RemainingDays < 0
	return &d, nil
}

// ListFinanceDeposits 全部定存（在存在前按到期日升序，已结清沉底留档）。
func (s *Store) ListFinanceDeposits() ([]FinanceDeposit, error) {
	rows, err := s.db.Query(`SELECT ` + financeDepositCols + ` FROM finance_deposits
		ORDER BY status = 'settled', maturity_date, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FinanceDeposit
	for rows.Next() {
		d, err := scanFinanceDeposit(func(dst ...any) error { return rows.Scan(dst...) })
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// GetFinanceDeposit 单条定存。
func (s *Store) GetFinanceDeposit(id int64) (*FinanceDeposit, error) {
	d, err := scanFinanceDeposit(func(dst ...any) error {
		return s.db.QueryRow(`SELECT `+financeDepositCols+` FROM finance_deposits WHERE id = ?`, id).Scan(dst...)
	})
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("定期存款不存在")
	}
	return d, err
}

// validateFinanceDeposit 新增/编辑共用校验：金额/利率/期限合法、日期格式与先后；
// 到期日留空按 起始+期限 自动推算。
func validateFinanceDeposit(d *FinanceDeposit) error {
	d.Name = strings.TrimSpace(d.Name)
	d.Depositor = strings.TrimSpace(d.Depositor)
	d.Notes = strings.TrimSpace(d.Notes)
	if d.Name == "" {
		return fmt.Errorf("请填写存款名称")
	}
	if utf8.RuneCountInString(d.Name) > 50 {
		return fmt.Errorf("存款名称最长 50 字")
	}
	if utf8.RuneCountInString(d.Depositor) > 50 {
		return fmt.Errorf("存款人姓名最长 50 字")
	}
	if d.DepositMethod != "online" && d.DepositMethod != "paper" {
		d.DepositMethod = ""
	}
	d.DepositType = strings.TrimSpace(d.DepositType)
	if utf8.RuneCountInString(d.DepositType) > 50 {
		return fmt.Errorf("存款类型最长 50 字")
	}
	if utf8.RuneCountInString(d.Notes) > 500 {
		return fmt.Errorf("备注最长 500 字")
	}
	if math.IsNaN(d.Principal) || math.IsInf(d.Principal, 0) || d.Principal <= 0 {
		return fmt.Errorf("本金必须大于 0")
	}
	if d.Principal > 1e9 {
		return fmt.Errorf("本金过大")
	}
	d.Principal = round2(d.Principal)
	if math.IsNaN(d.Rate) || math.IsInf(d.Rate, 0) || d.Rate < 0 {
		return fmt.Errorf("年利率不能为负数")
	}
	if d.Rate > 100 {
		return fmt.Errorf("年利率过大")
	}
	d.Rate = round3(d.Rate)
	if d.TermMonths <= 0 || d.TermMonths > 600 {
		return fmt.Errorf("存期（月）应为 1~600")
	}
	start, err := time.ParseInLocation("2006-01-02", d.StartDate, time.Local)
	if err != nil {
		return fmt.Errorf("起息日期格式应为 YYYY-MM-DD")
	}
	if d.MaturityDate == "" {
		d.MaturityDate = start.AddDate(0, d.TermMonths, 0).Format("2006-01-02")
	}
	end, err := time.ParseInLocation("2006-01-02", d.MaturityDate, time.Local)
	if err != nil {
		return fmt.Errorf("到期日期格式应为 YYYY-MM-DD")
	}
	if end.Before(start) {
		return fmt.Errorf("到期日期不能早于起息日期")
	}
	if d.Status != "active" && d.Status != "settled" {
		d.Status = "active"
	}
	d.Interest = depositInterest(d)
	d.MaturityValue = round2(d.Principal + d.Interest)
	return nil
}

// CreateFinanceDeposit 新建定存。
func (s *Store) CreateFinanceDeposit(d *FinanceDeposit) error {
	if err := validateFinanceDeposit(d); err != nil {
		return err
	}
	now := time.Now().Unix()
	res, err := s.db.Exec(`INSERT INTO finance_deposits (name, depositor, deposit_method, deposit_type, principal, rate, term_months, start_date, maturity_date, status, notes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.Name, d.Depositor, d.DepositMethod, d.DepositType, d.Principal, d.Rate, d.TermMonths, d.StartDate, d.MaturityDate, d.Status, d.Notes, now, now)
	if err != nil {
		return err
	}
	d.ID, _ = res.LastInsertId()
	d.CreatedAt, d.UpdatedAt = now, now
	return nil
}

// UpdateFinanceDeposit 编辑定存：到期日有变动时重置 10 日提醒标记（改期后新
// 日期进窗能再次提醒）；状态不在编辑链路改，走 SettleFinanceDeposit。
func (s *Store) UpdateFinanceDeposit(d *FinanceDeposit) error {
	if err := validateFinanceDeposit(d); err != nil {
		return err
	}
	cur, err := s.GetFinanceDeposit(d.ID)
	if err != nil {
		return err
	}
	if cur.MaturityDate != d.MaturityDate {
		d.Notify10dAt = nil
	} else {
		d.Notify10dAt = cur.Notify10dAt
	}
	res, err := s.db.Exec(`UPDATE finance_deposits SET name = ?, depositor = ?, deposit_method = ?, deposit_type = ?, principal = ?, rate = ?, term_months = ?,
		start_date = ?, maturity_date = ?, notify_10d_at = ?, notes = ?, updated_at = ?
		WHERE id = ?`,
		d.Name, d.Depositor, d.DepositMethod, d.DepositType, d.Principal, d.Rate, d.TermMonths, d.StartDate, d.MaturityDate,
		d.Notify10dAt, d.Notes, time.Now().Unix(), d.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("定期存款不存在")
	}
	return nil
}

// DeleteFinanceDeposit 删除定存（物理删除，任意状态）。
func (s *Store) DeleteFinanceDeposit(id int64) error {
	res, err := s.db.Exec(`DELETE FROM finance_deposits WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("定期存款不存在")
	}
	return nil
}

// SettleFinanceDeposit 结清定存（唯一出账入口）：置 settled 留档，提醒出窗
// 静默；不存在或重复结清分别报错。
func (s *Store) SettleFinanceDeposit(id int64) error {
	now := time.Now().Unix()
	res, err := s.db.Exec(`UPDATE finance_deposits SET status = 'settled', settled_at = ?, updated_at = ?
		WHERE id = ? AND status = 'active'`, now, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var status string
		if qerr := s.db.QueryRow(`SELECT status FROM finance_deposits WHERE id = ?`, id).Scan(&status); qerr == sql.ErrNoRows {
			return fmt.Errorf("定期存款不存在")
		}
		return fmt.Errorf("该笔定存已结清")
	}
	return nil
}

// DueFinanceDeposits 提醒调度取数：active 且到期日 ≤ today+windowDays（含已
// 逾期未结清）、前 10 日提醒未发过的定存。
func (s *Store) DueFinanceDeposits(windowDays int) ([]FinanceDeposit, error) {
	limit := time.Now().AddDate(0, 0, windowDays).Format("2006-01-02")
	rows, err := s.db.Query(`SELECT `+financeDepositCols+` FROM finance_deposits
		WHERE status = 'active' AND notify_10d_at IS NULL AND maturity_date <= ?
		ORDER BY maturity_date, id`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FinanceDeposit
	for rows.Next() {
		d, err := scanFinanceDeposit(func(dst ...any) error { return rows.Scan(dst...) })
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// MarkFinanceDepositNotified 记录 10 日提醒已发送。
func (s *Store) MarkFinanceDepositNotified(id int64, at int64) error {
	_, err := s.db.Exec(`UPDATE finance_deposits SET notify_10d_at = ? WHERE id = ?`, at, id)
	return err
}

// FinanceDepositStats 定存统计（GET /finance-deposits 一次带回，服务端现算）：
// 在存本金/在存到期利息合计/10 天内到期（含已逾期未结清）/已结清笔数。
type FinanceDepositStats struct {
	ActiveCount     int     `json:"active_count"`
	ActivePrincipal float64 `json:"active_principal"`
	ActiveInterest  float64 `json:"active_interest"` // 在存定存到期利息合计（单利）
	DueSoon         int     `json:"due_soon"`        // 10 天内到期（含已逾期未结清）
	SettledCount    int     `json:"settled_count"`
}

// FinanceDepositStats 聚合定存统计。
func (s *Store) FinanceDepositStats() (*FinanceDepositStats, error) {
	out := &FinanceDepositStats{}
	if err := s.db.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN status = 'active' THEN principal END), 0),
		COUNT(CASE WHEN status = 'settled' THEN 1 END),
		COUNT(CASE WHEN status = 'active' THEN 1 END)
		FROM finance_deposits`).Scan(&out.ActivePrincipal, &out.SettledCount, &out.ActiveCount); err != nil {
		return nil, err
	}
	out.ActivePrincipal = round2(out.ActivePrincipal)
	// 在存利息与 10 天内到期按行算（利息是三列积，SQL 拼易错）
	rows, err := s.db.Query(`SELECT principal, rate, term_months, maturity_date FROM finance_deposits WHERE status = 'active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	soon := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
	for rows.Next() {
		var d FinanceDeposit
		if err := rows.Scan(&d.Principal, &d.Rate, &d.TermMonths, &d.MaturityDate); err != nil {
			return nil, err
		}
		out.ActiveInterest += depositInterest(&d)
		if d.MaturityDate <= soon {
			out.DueSoon++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.ActiveInterest = round2(out.ActiveInterest)
	return out, nil
}

// HomePageFinance 主页统计卡（定存口径 2026-12-01）：Total=在存本金合计；
// DueSoon=10 天内到期（含已逾期未结清）笔数——主页卡只在 DueSoon>0 时显示
// （按需显隐口径）。
type HomePageFinance struct {
	Total   float64 `json:"total"`
	DueSoon int     `json:"due_soon"`
}

// FinanceHomeStats 主页统计卡取数（轻量两查询，主页高频轮询）。
func (s *Store) FinanceHomeStats() (*HomePageFinance, error) {
	out := &HomePageFinance{}
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(principal), 0) FROM finance_deposits WHERE status = 'active'`).Scan(&out.Total); err != nil {
		return nil, err
	}
	out.Total = round2(out.Total)
	soon := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM finance_deposits WHERE status = 'active' AND maturity_date <= ?`, soon).Scan(&out.DueSoon); err != nil {
		return nil, err
	}
	return out, nil
}

// FinanceBreakdownRow 统计图分组行（Name 为组原值：存款人姓名/类型串/方式
// online|paper，空串=未填，前端负责回落文案）。
type FinanceBreakdownRow struct {
	Name  string  `json:"name"`
	Total float64 `json:"total"` // 在存本金合计
	Count int     `json:"count"`
}

// FinanceBreakdown 三维度统计（一次取齐，前端切维度免重拉）。
type FinanceBreakdown struct {
	ByDepositor []FinanceBreakdownRow `json:"by_depositor"`
	ByType      []FinanceBreakdownRow `json:"by_type"`
	ByMethod    []FinanceBreakdownRow `json:"by_method"`
}

// FinanceBreakdown 在存定存按 存款人/类型/方式 分组的本金合计（各按合计降序）。
func (s *Store) FinanceBreakdown() (*FinanceBreakdown, error) {
	out := &FinanceBreakdown{}
	groups := []struct {
		col string
		dst *[]FinanceBreakdownRow
	}{
		{"depositor", &out.ByDepositor},
		{"deposit_type", &out.ByType},
		{"deposit_method", &out.ByMethod},
	}
	for _, g := range groups {
		rows, err := s.db.Query(`SELECT COALESCE(` + g.col + `, ''), COALESCE(SUM(principal), 0), COUNT(*)
			FROM finance_deposits WHERE status = 'active' GROUP BY ` + g.col)
		if err != nil {
			return nil, err
		}
		list := []FinanceBreakdownRow{}
		for rows.Next() {
			var r FinanceBreakdownRow
			if err := rows.Scan(&r.Name, &r.Total, &r.Count); err != nil {
				rows.Close()
				return nil, err
			}
			r.Total = round2(r.Total)
			list = append(list, r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		sort.Slice(list, func(i, j int) bool { return list[i].Total > list[j].Total })
		*g.dst = list
	}
	return out, nil
}

// FinanceDepositTypes 存款类型清单 = 内置四类 + settings 键里手动追加的
// 自定义类型（去重保序；键缺失/坏 JSON 回落纯内置清单）。
func (s *Store) FinanceDepositTypes() ([]string, error) {
	out := append([]string{}, financeDefaultDepositTypes...)
	raw, _, err := s.GetSetting(financeDepositTypeKey)
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return out, nil
	}
	var custom []string
	if err := json.Unmarshal([]byte(raw), &custom); err != nil {
		return out, nil // 坏数据回落内置清单，不阻塞表单
	}
	seen := map[string]bool{}
	for _, t := range out {
		seen[t] = true
	}
	for _, t := range custom {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out, nil
}

// AddFinanceDepositType 手动追加存款类型（trim 去重，内置四类重名时静默忽略；
// 上限 50 个防滥用）。返回追加后的完整清单。
func (s *Store) AddFinanceDepositType(name string) ([]string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("请填写类型名称")
	}
	if utf8.RuneCountInString(name) > 50 {
		return nil, fmt.Errorf("类型名称最长 50 字")
	}
	cur, err := s.FinanceDepositTypes()
	if err != nil {
		return nil, err
	}
	for _, t := range cur {
		if t == name {
			return cur, nil
		}
	}
	if len(cur) >= 50 {
		return nil, fmt.Errorf("类型数量已达上限")
	}
	cur = append(cur, name)
	// 只持久化自定义段（内置四类之外的），键随清单增长幂等重写
	custom := cur[len(financeDefaultDepositTypes):]
	buf, err := json.Marshal(custom)
	if err != nil {
		return nil, err
	}
	if err := s.SetSetting(financeDepositTypeKey, string(buf)); err != nil {
		return nil, err
	}
	return cur, nil
}
