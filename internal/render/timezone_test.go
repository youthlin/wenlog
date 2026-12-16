package render

import (
	"bytes"
	"html"
	"html/template"
	"testing"
	"time"
)

func TestRequestTimezonePreservesStoredInstant(t *testing.T) {
	original := time.Unix(1797391159, 0).UTC()
	tpl := template.Must(template.New("sample").Funcs(CommonFuncMap()).Parse(`{{fmt_date_time .Time}}|{{fmt_date_time_iso .Time}}|{{fmt_date_time_local .Time}}`))
	for _, tt := range []struct{ zone, want string }{
		{"Asia/Shanghai", "2026-12-16 11:19:19 (Asia/Shanghai)|2026-12-16T11:19:19+08:00|2026-12-16T11:19"},
		{"UTC", "2026-12-16 03:19:19 (UTC)|2026-12-16T03:19:19Z|2026-12-16T03:19"},
	} {
		data := map[string]any{"Timezone": tt.zone, "Time": original}
		cloned, err := cloneTemplateForRequest(tpl, &RequestContext{Data: data})
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := cloned.ExecuteTemplate(&out, "sample", data); err != nil {
			t.Fatal(err)
		}
		if html.UnescapeString(out.String()) != tt.want {
			t.Fatalf("%s: got %s, want %s", tt.zone, out.String(), tt.want)
		}
	}
	if original.Unix() != 1797391159 {
		t.Fatal("stored instant changed")
	}
}
