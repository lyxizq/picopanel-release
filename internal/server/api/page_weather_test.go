package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"lz-monitor/internal/server/store"
)

// TestPageWeatherLatestDropExpired HA 胶囊读库直出：采样里已过失效时间的预警
// 下发前剔除（夜间静默期不采样，到期预警否则会滞留到 5:30 后），未到期的原样
// 保留。
func TestPageWeatherLatestDropExpired(t *testing.T) {
	r, s, token, _, _ := newIntegrationRouter(t)
	p, _ := s.GetPageSettings()
	p.WeatherEnabled = true
	p.WeatherMode = "manual"
	p.WeatherCity = "北京"
	p.WeatherLat, p.WeatherLon = 39.9, 116.4
	if err := s.SavePageSettings(p); err != nil {
		t.Fatal(err)
	}
	end := func(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339) }
	data := fmt.Sprintf(`{"city":"北京","current":{"temp":1},"warnings":[
		{"title":"还在生效","end":%q},{"title":"已经到期","end":%q},{"title":"没有失效时间"}]}`,
		end(time.Hour), end(-time.Minute))
	if err := s.RecordWXSample(store.WXSample{Loc: "39.90,116.40", Temp: 1, TS: time.Now().Unix(), Data: data}); err != nil {
		t.Fatal(err)
	}

	w := doJSON(r, http.MethodGet, "/api/v1/page/weather/latest", token, "")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, "已经到期") || !strings.Contains(body, "还在生效") || !strings.Contains(body, "没有失效时间") {
		t.Fatalf("到期预警应剔除、其余保留: %s", body)
	}
}
