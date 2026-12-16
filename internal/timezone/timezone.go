// Package timezone 统一站点显示和定时任务使用的时区，不改变时间代表的绝对时刻。
package timezone

import (
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // 单二进制部署时不依赖宿主机安装时区数据库。
)

const Default = "Asia/Shanghai"

func Parse(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = Default
	}
	if name == "Local" {
		return nil, fmt.Errorf("请使用明确的 IANA 时区名称")
	}
	return time.LoadLocation(name)
}

func Location(name string) *time.Location {
	location, err := Parse(name)
	if err != nil {
		location, _ = Parse(Default)
	}
	return location
}

func Display(t time.Time, location *time.Location) string {
	if t.IsZero() {
		return ""
	}
	return t.In(location).Format("2006-01-02 15:04:05") + " (" + location.String() + ")"
}
