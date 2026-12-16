package store

import (
	"context"
	"testing"
	"time"

	"github.com/youthlin/wenlog/internal/consts"
	"github.com/youthlin/wenlog/internal/model"
	"github.com/youthlin/wenlog/internal/timezone"
)

func TestScheduledPublicationComparesInstantsAcrossTimezones(t *testing.T) {
	st, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now()
	posts := []model.Post{
		{Title: "past Shanghai", Status: model.StatusScheduled, PublishedAt: now.Add(-time.Hour).In(timezone.Location("Asia/Shanghai"))},
		{Title: "future New York", Status: model.StatusScheduled, PublishedAt: now.Add(time.Hour).In(timezone.Location("America/New_York"))},
	}
	if err := st.DB(ctx).Create(&posts).Error; err != nil {
		t.Fatal(err)
	}
	count, err := st.PublishScheduled(ctx)
	if err != nil || count != 1 {
		t.Fatalf("published=%d err=%v", count, err)
	}
	var results []model.Post
	st.DB(ctx).Order("id").Find(&results)
	if results[0].Status != model.StatusPublished || results[1].Status != model.StatusScheduled {
		t.Fatal("scheduled publication used wall-clock values instead of instants")
	}
}

func TestArchiveMonthsUseSiteTimezone(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	original := time.Date(2025, 12, 31, 20, 0, 0, 0, time.UTC)
	p := model.Post{ID: 42, Status: model.StatusPublished, PostType: model.PostTypePost, PublishedAt: original}
	if err := st.SavePost(ctx, &p); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		zone  string
		year  int
		month int
	}{
		{"Asia/Shanghai", 2026, 1},
		{"UTC", 2025, 12},
		{"America/New_York", 2025, 12},
	} {
		if err := st.SetSetting(ctx, consts.SettingsSiteTimezone, tt.zone); err != nil {
			t.Fatal(err)
		}
		loader, err := st.LoadAllCached(ctx)
		if err != nil {
			t.Fatal(err)
		}
		months := loader.ArchiveMonths()
		if len(months) != 1 || months[0].Year != tt.year || months[0].Month != tt.month || months[0].Count != 1 {
			t.Fatalf("%s archive months=%+v", tt.zone, months)
		}
		if !loader.Posts[p.ID].PublishedAt.Equal(original) {
			t.Fatal("archive grouping changed the stored instant")
		}
	}
}
