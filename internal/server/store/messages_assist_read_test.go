package store

import (
	"testing"
	"time"
)

// TestAssistMessagesBornRead 助理播报消息落库即已读（2026-12-30 用户指定）：
// 早报/天气预警/空气是日常播报不是待办，不该挂未读红点——deliver 写入时自带
// read_at，角标/仅看未读/红点全部不出现；存量未读 assist 由启动迁移回填；
// 其他类型消息不受影响。
func TestAssistMessagesBornRead(t *testing.T) {
	s := openTestStore(t)
	now := time.Now().Unix()

	// 新口径：deliver 传入 ReadAt → 角标不增
	if err := s.CreateMessage(&Message{Type: "assist", Title: "每日早报", UserID: 0, CreatedAt: now, ReadAt: &now}); err != nil {
		t.Fatal(err)
	}
	// 旧口径存量：无 ReadAt 的 assist + 其他类型各一条 → 角标只数非 assist 的
	if err := s.CreateMessage(&Message{Type: "assist", Title: "空气质量", UserID: 0, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateMessage(&Message{Type: "alert", Title: "CPU", UserID: 0, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.ListMessages(0, "", false, 1, 100); p.Unread != 2 {
		t.Fatalf("回填前旧口径 assist 与 alert 都未读，角标应 2 条: unread=%d", p.Unread)
	}

	// 启动迁移：存量未读 assist 标已读（read_at=created_at），alert 不动
	if err := MigrateAssistMessagesRead(s.DB()); err != nil {
		t.Fatal(err)
	}
	p, err := s.ListMessages(0, "", false, 1, 100)
	if err != nil || p.Unread != 1 {
		t.Fatalf("回填后角标应仍只数 alert 1 条: unread=%d err=%v", p.Unread, err)
	}
	byType := map[string]*int64{}
	for i := range p.Items {
		byType[p.Items[i].Type] = p.Items[i].ReadAt
	}
	if byType["assist"] == nil || *byType["assist"] != now {
		t.Fatalf("assist 应带 read_at=created_at: %+v", byType)
	}
	if byType["alert"] != nil {
		t.Fatalf("alert 应保持未读: %+v", byType)
	}

	// 重跑迁移幂等：零变化
	if err := MigrateAssistMessagesRead(s.DB()); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.ListMessages(0, "", false, 1, 100); p.Unread != 1 {
		t.Fatalf("重跑迁移后角标不应变化: unread=%d", p.Unread)
	}
}
