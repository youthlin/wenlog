package render

import (
	"html/template"
	"time"

	"github.com/youthlin/wenlog/internal/timezone"
)

// TimeFuncMap 在请求的模板副本中绑定时区，避免修改共享模板或全局 time.Local。
func TimeFuncMap(name string) template.FuncMap {
	loc := timezone.Location(name)
	format := func(t time.Time, layout string) string {
		if t.IsZero() {
			return ""
		}
		return t.In(loc).Format(layout)
	}
	return template.FuncMap{
		"fmt_date":            func(t time.Time) string { return format(t, "2006-01-02") },
		"fmt_date_time":       func(t time.Time) string { return timezone.Display(t, loc) },
		"fmt_date_time_iso":   func(t time.Time) string { return format(t, time.RFC3339) },
		"fmt_date_time_local": func(t time.Time) string { return format(t, "2006-01-02T15:04") },
		"year":                func(t time.Time) int { return t.In(loc).Year() },
	}
}

func requestTimezone(ctx *RequestContext) string {
	if ctx == nil {
		return ""
	}
	name, _ := dataValue(ctx.Data, "Timezone").(string)
	return name
}
