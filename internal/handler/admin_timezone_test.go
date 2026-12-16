package handler

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/youthlin/wenlog/internal/consts"
	"github.com/youthlin/wenlog/internal/middleware"
	"github.com/youthlin/wenlog/internal/model"
	"github.com/youthlin/wenlog/internal/permalink"
	renderx "github.com/youthlin/wenlog/internal/render"
	"github.com/youthlin/wenlog/internal/store"
)

func TestSaveTimezoneDoesNotChangePostDates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	// 验证操作只更改时区设置，原数据库时间字段保持原值。
	if err := st.DB(context.Background()).Exec(`INSERT INTO posts (id,title,published_at,modified_at) VALUES (99,'time test','2026-12-16 03:19:19+00:00','2026-12-16 03:19:19+00:00')`).Error; err != nil {
		t.Fatal(err)
	}
	var before string
	st.DB(context.Background()).Raw("SELECT published_at FROM posts WHERE id=99").Scan(&before)
	h := &Admin{st: st}
	r := gin.New()
	r.Use(sessions.Sessions("tz", cookie.NewStore([]byte("timezone-test-key"))))
	r.SetHTMLTemplate(template.Must(template.New("admin_settings.gohtml").Parse(`{{.Error}}|{{.SiteTimezoneValue}}`)))
	r.POST("/admin/settings/timezone", h.SaveTimezoneSettings)
	post := func(value string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/admin/settings/timezone", strings.NewReader(url.Values{"site_timezone": {value}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	if w := post("UTC"); w.Code != http.StatusSeeOther {
		t.Fatalf("valid timezone status=%d", w.Code)
	}
	if w := post("invalid/timezone"); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid timezone status=%d", w.Code)
	}
	name, err := st.GetSetting(context.Background(), consts.SettingsSiteTimezone)
	if err != nil || name != "UTC" {
		t.Fatalf("timezone=%s err=%v", name, err)
	}
	var after string
	st.DB(context.Background()).Raw("SELECT published_at FROM posts WHERE id=99").Scan(&after)
	if after != before {
		t.Fatalf("stored timestamp changed: %s -> %s", before, after)
	}
	parsed := parsePublishedAt("2026-12-16T11:19", st.Timezone(context.Background()))
	if parsed.UTC().Hour() != 11 {
		t.Fatal("UTC input parsed in a different timezone")
	}
	st.SetSetting(context.Background(), consts.SettingsSiteTimezone, "Asia/Shanghai")
	parsed = parsePublishedAt("2026-12-16T11:19", st.Timezone(context.Background()))
	if parsed.UTC().Hour() != 3 {
		t.Fatal("Shanghai input parsed in server timezone")
	}
}

func TestSavePostStoresUTCAndPreservesUTCPermalink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldPattern := permalink.CurrentPostPattern()
	permalink.SetPostPattern(consts.SettingsPostPermalinkDefault)
	t.Cleanup(func() { permalink.SetPostPattern(oldPattern) })
	original := time.Date(2025, 12, 31, 16, 30, 0, 0, time.UTC)
	for _, tt := range []struct {
		name     string
		zone     string
		previous time.Time
		isNew    bool
	}{
		{"UTC input", "UTC", original, false},
		{"Shanghai input", "Asia/Shanghai", original, false},
		{"New York input", "America/New_York", original, false},
		{"new UTC record", "Asia/Shanghai", original, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			st, err := store.Open(t.TempDir() + "/test.db")
			if err != nil {
				t.Fatal(err)
			}
			if err := st.SetSetting(ctx, consts.SettingsSiteTimezone, tt.zone); err != nil {
				t.Fatal(err)
			}
			author := model.User{Username: "writer", Role: model.RoleAdmin}
			if err := st.DB(ctx).Create(&author).Error; err != nil {
				t.Fatal(err)
			}
			cat := model.Category{Name: "分类", Slug: "category"}
			if err := st.DB(ctx).Create(&cat).Error; err != nil {
				t.Fatal(err)
			}
			p := model.Post{ID: 42, Title: "原文章", Slug: "post", PostType: model.PostTypePost,
				Status: model.StatusPublished, AuthorID: author.ID, PublishedAt: tt.previous}
			oldURL := permalink.Post(&p)
			form := url.Values{"title": {"修改正文"}, "slug": {p.Slug}, "post_type": {p.PostType},
				"status": {p.Status}, "content_md": {"修改后的正文"}, "category_ids": {fmt.Sprint(cat.ID)},
				"published_at": {tt.previous.In(st.Timezone(ctx)).Format("2006-01-02T15:04")}}
			if !tt.isNew {
				if err := st.SavePostWithTerms(ctx, &p, []uint{cat.ID}, nil); err != nil {
					t.Fatal(err)
				}
				form.Set("id", fmt.Sprint(p.ID))
			} else {
				p.ID = 1
			}
			h := &Admin{st: st}
			r := gin.New()
			r.Use(sessions.Sessions("post_timezone", cookie.NewStore([]byte("post-timezone-test-key"))))
			r.POST("/admin/post", func(c *gin.Context) {
				sessions.Default(c).Set(middleware.SessionUserKey, author.ID)
				sessions.Default(c).Set(middleware.SessionRoleKey, author.Role)
				c.Set(ctxKeyCurrentUser, &author)
			}, h.SavePost)
			req := httptest.NewRequest(http.MethodPost, "/admin/post", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusSeeOther {
				t.Fatalf("save status=%d body=%s", w.Code, w.Body.String())
			}
			saved, err := st.AdminGetPost(ctx, p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !saved.PublishedAt.Equal(tt.previous) {
				t.Fatalf("publication instant changed: %s -> %s", tt.previous, saved.PublishedAt)
			}
			if _, offset := saved.PublishedAt.Zone(); offset != 0 {
				t.Fatalf("publication time is not UTC: %s", saved.PublishedAt)
			}
			if tt.isNew {
				return
			}
			if got := permalink.Post(saved); got != oldURL {
				t.Fatalf("permalink changed: %s -> %s", oldURL, got)
			}
			loader, err := st.LoadAll(ctx)
			if err != nil {
				t.Fatal(err)
			}
			match, ok := permalink.ParsePostPath(oldURL)
			if !ok {
				t.Fatalf("cannot parse original permalink %s", oldURL)
			}
			if _, err := loader.ResolvePostByPath(oldURL, match); err != nil {
				t.Fatalf("original permalink no longer resolves: %v", err)
			}
		})
	}
}

func TestArchiveGroupMatchesSiteTimezoneDate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, consts.SettingsSiteTimezone, "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	p := model.Post{ID: 42, Title: "跨年文章", Status: model.StatusPublished, PostType: model.PostTypePost,
		PublishedAt: time.Date(2025, 12, 31, 20, 0, 0, 0, time.UTC)}
	if err := st.SavePost(ctx, &p); err != nil {
		t.Fatal(err)
	}
	loader, err := st.LoadAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	renderer, err := renderx.New(fstest.MapFS{"archive.gohtml": {Data: []byte(`{{range .Groups}}{{.Year}}|{{range .Posts}}{{fmt_date .PublishedAt}}{{end}}{{end}}`)}})
	if err != nil {
		t.Fatal(err)
	}
	h := &Public{st: st, renderer: renderer}
	r := gin.New()
	r.Use(sessions.Sessions("archive_timezone", cookie.NewStore([]byte("archive-timezone-test-key"))))
	r.GET("/archive", func(c *gin.Context) { h.renderArchive(c, &model.Post{Title: "归档"}, loader) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/archive", nil))
	if w.Code != http.StatusOK || w.Body.String() != "2026|2026-01-01" {
		t.Fatalf("archive status=%d body=%s", w.Code, w.Body.String())
	}
}
