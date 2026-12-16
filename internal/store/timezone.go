package store

import (
	"context"
	"time"

	"github.com/youthlin/wenlog/internal/consts"
	"github.com/youthlin/wenlog/internal/timezone"
)

func (s *Store) Timezone(ctx context.Context) *time.Location {
	name, _ := s.GetSetting(ctx, consts.SettingsSiteTimezone)
	return timezone.Location(name)
}
