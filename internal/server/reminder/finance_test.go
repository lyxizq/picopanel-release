package reminder

import (
	"strings"
	"testing"
	"time"

	"lz-monitor/internal/server/store"
)

func financeMessages(t *testing.T, s *store.Store) []store.Message {
	t.Helper()
	p, err := s.ListMessages(0, "finance", false, 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	return p.Items
}

// TestSweepFinanceDeposits 定存到期 10 日提醒（2026-12-01 收窄版）：10 日窗内
// 各推一次（含逾期补推）、打标后重扫不重发、同日多笔合并一条、结清出窗静默、
// 窗外不推；文案带利息与本息。
func TestSweepFinanceDeposits(t *testing.T) {
	s := openTest(t)
	start := time.Now().AddDate(0, 0, -100).Format("2006-01-02")

	// A：5 天后到期（进 10 日窗）；B：昨天到期（进窗，补推语义，文案走逾期段）；
	// C：11 天后到期（不进窗）
	dA := &store.FinanceDeposit{Name: "A 五万定", Principal: 50000, Rate: 3, TermMonths: 12,
		StartDate: start, MaturityDate: time.Now().AddDate(0, 0, 5).Format("2006-01-02")}
	if err := s.CreateFinanceDeposit(dA); err != nil {
		t.Fatal(err)
	}
	dB := &store.FinanceDeposit{Name: "B 三万定", Principal: 30000, Rate: 2, TermMonths: 12,
		StartDate: start, MaturityDate: time.Now().AddDate(0, 0, -1).Format("2006-01-02")}
	if err := s.CreateFinanceDeposit(dB); err != nil {
		t.Fatal(err)
	}
	dC := &store.FinanceDeposit{Name: "C 一万定", Principal: 10000, Rate: 2, TermMonths: 12,
		StartDate: start, MaturityDate: time.Now().AddDate(0, 0, 11).Format("2006-01-02")}
	if err := s.CreateFinanceDeposit(dC); err != nil {
		t.Fatal(err)
	}

	// 第一轮：A、B 各一条（单笔形态）
	sweepFinanceDeposits(s)
	msgs := financeMessages(t, s)
	if len(msgs) != 2 {
		t.Fatalf("首轮应 2 条（A+B）: %d", len(msgs))
	}
	foundA, foundB := false, false
	for _, m := range msgs {
		if m.RefID == dA.ID {
			foundA = true
			if !containsAll(m.Content, "5 天后", "1500", "51500") { // 息 50000×3%×1 = 1500
				t.Fatalf("A 文案异常: %s", m.Content)
			}
		}
		if m.RefID == dB.ID {
			foundB = true
			if !containsAll(m.Content, "逾期", "600", "30600") { // 息 30000×2%×1 = 600
				t.Fatalf("B（逾期）文案异常: %s", m.Content)
			}
		}
	}
	if !foundA || !foundB {
		t.Fatalf("两条消息缺失: A=%v B=%v", foundA, foundB)
	}

	// 重扫不重发
	sweepFinanceDeposits(s)
	if msgs = financeMessages(t, s); len(msgs) != 2 {
		t.Fatalf("打标后重扫不应重发: %d", len(msgs))
	}

	// C 到期（改期到昨天重置标记）+ D 同日 → 同日合并一条
	dC.MaturityDate = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	if err := s.UpdateFinanceDeposit(dC); err != nil {
		t.Fatal(err)
	}
	dD := &store.FinanceDeposit{Name: "D 两万定", Principal: 20000, Rate: 2, TermMonths: 12,
		StartDate: start, MaturityDate: time.Now().AddDate(0, 0, -1).Format("2006-01-02")}
	if err := s.CreateFinanceDeposit(dD); err != nil {
		t.Fatal(err)
	}
	sweepFinanceDeposits(s)
	msgs = financeMessages(t, s)
	if len(msgs) != 3 || !strings.Contains(msgs[0].Title, "2 笔") ||
		!containsAll(msgs[0].Content, "C 一万定", "D 两万定") {
		t.Fatalf("同日到期应合并一条（累计 3 条）: %d | %+v", len(msgs), msgs)
	}

	// 结清 B（出窗）：再扫不因结清产生新消息
	if err := s.SettleFinanceDeposit(dB.ID); err != nil {
		t.Fatal(err)
	}
	sweepFinanceDeposits(s)
	if msgs = financeMessages(t, s); len(msgs) != 3 {
		t.Fatalf("结清后不应有新消息: %d", len(msgs))
	}

	// 大额定存（≥100 万）：推送金额不得走科学计数法（如 1.53e+06）
	dBig := &store.FinanceDeposit{Name: "大额存单", Principal: 1500000, Rate: 2, TermMonths: 12,
		StartDate: start, MaturityDate: time.Now().AddDate(0, 0, 3).Format("2006-01-02")}
	if err := s.CreateFinanceDeposit(dBig); err != nil {
		t.Fatal(err)
	}
	sweepFinanceDeposits(s)
	msgs = financeMessages(t, s)
	if len(msgs) != 4 || !containsAll(msgs[0].Content, "30000", "1530000") || strings.Contains(msgs[0].Content, "e+") {
		t.Fatalf("大额金额不应出现科学计数法: %s", msgs[0].Content)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
