package handler

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gin-gonic/gin"
	gettext "github.com/youthlin/t"

	"github.com/youthlin/wenlog/hook"
	"github.com/youthlin/wenlog/internal/i18n"
	"github.com/youthlin/wenlog/internal/model"
	"github.com/youthlin/wenlog/internal/permalink"
	renderx "github.com/youthlin/wenlog/internal/render"
)

// --- 文章/页面 ---

// ListPosts 后台文章/页面列表。type 查询参数区分。
func (h *Admin) ListPosts(c *gin.Context) {
	tr := i18n.Get(c)
	pt := c.DefaultQuery("type", model.PostTypePost)
	if pt != model.PostTypePost && pt != model.PostTypePage {
		pt = model.PostTypePost
	}
	keyword := strings.TrimSpace(c.Query("q"))
	categoryID := uint(atoiDefault(c.Query("category_id"), 0))
	tagID := uint(atoiDefault(c.Query("tag_id"), 0))
	if pt == model.PostTypePage {
		categoryID = 0
		tagID = 0
	}
	title := tr.T("文章管理")
	if pt == model.PostTypePage {
		title = tr.T("页面管理")
	}
	if pt == model.PostTypePost {
		if categoryID > 0 {
			for _, cat := range h.st.AllCategories(c) {
				if cat.ID == categoryID {
					title = tr.T("文章管理 · 分类：%s", cat.Name)
					break
				}
			}
		}
		if tagID > 0 {
			for _, tag := range h.st.AllTags(c) {
				if tag.ID == tagID {
					title = tr.T("文章管理 · 标签：%s", tag.Name)
					break
				}
			}
		}
	}
	if keyword != "" {
		title = tr.T("%s · 搜索：%s", title, keyword)
	}
	page := atoiDefault(c.Query("page"), 1)
	var authorID uint
	if h.currentUserRole(c) == model.RoleAuthor {
		authorID = currentUserID(c)
	}
	posts, total, err := h.st.AdminListPostsForAuthor(c, pt, page, adminPageSize, categoryID, tagID, keyword, authorID)
	if err != nil {
		h.serverError(c, err)
		return
	}
	data := h.base(c, title)
	data["Posts"] = posts
	data["Total"] = total
	data["PostType"] = pt
	data["CategoriesPageURL"] = termsPageURL("category")
	data["TagsPageURL"] = termsPageURL("tag")
	data["CategoryFilterID"] = categoryID
	data["TagFilterID"] = tagID
	data["Keyword"] = keyword
	data["AllCategories"] = h.st.AllCategories(c)
	data["AllTags"] = h.st.AllTags(c)
	data["ClearPostFilterURL"] = adminPostsListURL(pt, 1, 0, 0, "")
	data["Page"] = page
	pages := int((total + int64(adminPageSize) - 1) / int64(adminPageSize))
	data["Pages"] = pages
	if page > 1 {
		data["PrevPageURL"] = adminPostsListURL(pt, page-1, categoryID, tagID, keyword)
	}
	if page < pages {
		data["NextPageURL"] = adminPostsListURL(pt, page+1, categoryID, tagID, keyword)
	}
	c.HTML(http.StatusOK, "admin_posts.gohtml", data)
}

func adminPostsListURL(postType string, page int, categoryID, tagID uint, keyword string) string {
	v := url.Values{}
	v.Set("type", postType)
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if categoryID > 0 {
		v.Set("category_id", strconv.Itoa(int(categoryID)))
	}
	if tagID > 0 {
		v.Set("tag_id", strconv.Itoa(int(tagID)))
	}
	if strings.TrimSpace(keyword) != "" {
		v.Set("q", strings.TrimSpace(keyword))
	}
	return "/admin/posts?" + v.Encode()
}

// EditPostForm 显示新建/编辑表单。id=0 或缺省为新建。
func (h *Admin) EditPostForm(c *gin.Context) {
	tr := i18n.Get(c)
	pt := c.DefaultQuery("type", model.PostTypePost)
	data := h.base(c, tr.T("内容管理"))
	data["PostType"] = pt
	allCategories := h.st.AllCategories(c)
	data["AllCategories"] = allCategories
	data["SelectedCats"] = map[uint]bool{}
	data["TagsCSV"] = ""
	if idStr := c.Param("id"); idStr != "" && idStr != "new" {
		id, err := parseUintParam(idStr)
		if err != nil {
			h.notFound(c)
			return
		}
		p, err := h.st.AdminGetPost(c, id)
		if err != nil {
			h.notFound(c)
			return
		}
		if !h.canManagePost(c, p) {
			c.String(http.StatusForbidden, "Forbidden")
			return
		}
		data["Post"] = p
		data["PostType"] = p.PostType
		data["IsEdit"] = true
		// 当前选中的分类 ID 集合 + 标签名(逗号分隔),供模板回填。
		selected := map[uint]bool{}
		for _, cat := range p.Categories {
			selected[cat.ID] = true
		}
		data["SelectedCats"] = selected
		var tagNames []string
		for _, t := range p.Tags {
			tagNames = append(tagNames, t.Name)
		}
		data["TagsCSV"] = strings.Join(tagNames, ", ")
	} else if pt == model.PostTypePost {
		data["SelectedCats"] = defaultCategorySelection(allCategories)
	}
	c.HTML(http.StatusOK, "admin_post_edit.gohtml", data)
}

// postForm 是文章/页面编辑表单。正文统一为 Markdown。
type postForm struct {
	ID            uint   `form:"id"`
	Title         string `form:"title"`
	Slug          string `form:"slug"`
	ContentMD     string `form:"content_md"`
	CustomCSS     string `form:"custom_css"`
	Excerpt       string `form:"excerpt"`
	PostType      string `form:"post_type"`
	Status        string `form:"status"`
	CommentStatus string `form:"comment_status"`
	MenuOrder     int    `form:"menu_order"`
	CategoryIDs   []uint `form:"category_ids"`
	Tags          string `form:"tags"`
	PublishedAt   string `form:"published_at"` // HTML datetime-local: "2006-01-02T15:04"
}

// SavePost 保存文章/页面。正文以 Markdown 原文存 ContentMD,渲染后的 HTML 存 Content。
func (h *Admin) SavePost(c *gin.Context) {
	tr := i18n.Get(c)
	var f postForm
	if err := c.ShouldBind(&f); err != nil {
		h.serverError(c, err)
		return
	}
	if f.PostType != model.PostTypePage {
		f.PostType = model.PostTypePost
	}
	now := time.Now()
	if f.Status != model.StatusDraft {
		// 解析发布时间，若为未来时间则设为定时发布
		if pt, err := time.ParseInLocation("2006-01-02T15:04", f.PublishedAt, h.st.Timezone(c)); err == nil && pt.After(now) {
			f.Status = model.StatusScheduled
		} else {
			f.Status = model.StatusPublished
		}
	}
	allCategories := h.st.AllCategories(c)
	if f.PostType == model.PostTypePost && !hasSelectedCategory(f.CategoryIDs, allCategories) {
		h.postEditError(c, tr.T("请至少选择一个分类目录。"), f, allCategories, selectedCats(f.CategoryIDs))
		return
	}

	p, err := h.resolvePostForSave(c, f, now)
	if err != nil {
		if err == errPostNotFound {
			h.notFound(c)
		} else if err == errPostForbidden {
			c.String(http.StatusForbidden, "Forbidden")
		} else {
			h.serverError(c, err)
		}
		return
	}

	p.Title = strings.TrimSpace(f.Title)
	p.Slug = strings.TrimSpace(f.Slug)
	if f.PostType == model.PostTypePage {
		if err := h.validateAndCheckPageSlug(c, tr, f, p, allCategories); err != nil {
			return
		}
	} else {
		if err := h.validateAndCheckPostSlug(c, tr, f, p, allCategories); err != nil {
			return
		}
	}
	p.Excerpt = f.Excerpt
	p.CustomCSS = strings.TrimSpace(f.CustomCSS)
	p.PostType = f.PostType
	p.Status = f.Status
	p.CommentStatus = f.CommentStatus
	p.MenuOrder = f.MenuOrder
	p.ModifiedAt = now

	// 发布时间：表单有值时使用表单值，否则保持 resolvePostForSave 的默认值
	if f.PublishedAt != "" {
		if pt, err := time.ParseInLocation("2006-01-02T15:04", f.PublishedAt, h.st.Timezone(c)); err == nil {
			p.PublishedAt = pt.UTC()
		}
	}

	// 正文:Markdown 原文 + 基础渲染 HTML 一并保存；插件短代码等动态内容在前台渲染时按最新配置处理。
	p.ContentMD = f.ContentMD
	p.Content = renderx.RenderMarkdown(f.ContentMD)
	p.ContentFormat = model.FormatMarkdown

	// 仅文章关联分类/标签;页面不需要。
	if f.PostType == model.PostTypePost {
		tagNames := parseTags(f.Tags)
		if err := h.st.SavePostWithTerms(c, p, f.CategoryIDs, tagNames); err != nil {
			h.serverError(c, err)
			return
		}
	} else if err := h.st.SavePost(c, p); err != nil {
		h.serverError(c, err)
		return
	}

	// 保存修订版本（仅编辑已有文章时）
	if f.ID > 0 {
		if err := h.st.CreateRevision(c, p); err != nil && h.log != nil {
			h.log.WarnContext(c, "create revision", "post_id", p.ID, "error", err)
		}
	}

	c.Redirect(http.StatusSeeOther, "/admin/posts?type="+p.PostType)
}

// UpdateMenuOrder 行内编辑页面排序：支持直接设值或上移/下移。
func (h *Admin) UpdateMenuOrder(c *gin.Context) {
	id, err := parseUintParam(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "msg": "invalid id"})
		return
	}
	action := c.PostForm("action") // "set" | "up" | "down"
	switch action {
	case "up", "down":
		// 找到相邻页面并交换 menu_order
		pt := c.DefaultQuery("type", model.PostTypePage)
		page := atoiDefault(c.Query("page"), 1)
		keyword := strings.TrimSpace(c.Query("q"))
		posts, _, err := h.st.AdminListPosts(c, pt, page, adminPageSize, 0, 0, keyword)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "msg": "list failed"})
			return
		}
		// 找到当前页面在列表中的位置
		idx := -1
		for i, p := range posts {
			if p.ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			c.JSON(http.StatusNotFound, gin.H{"ok": false, "msg": "page not in list"})
			return
		}
		var targetID uint
		if action == "up" && idx > 0 {
			targetID = posts[idx-1].ID
		} else if action == "down" && idx < len(posts)-1 {
			targetID = posts[idx+1].ID
		}
		if targetID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"ok": false, "msg": "cannot move"})
			return
		}
		if err := h.st.SwapMenuOrder(c, id, targetID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "msg": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	default: // "set"
		orderStr := c.PostForm("order")
		order, err := strconv.Atoi(orderStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"ok": false, "msg": "invalid order"})
			return
		}
		if err := h.st.UpdateMenuOrder(c, id, order); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "msg": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

var errPostNotFound = errors.New("post not found")
var errPostForbidden = errors.New("post forbidden")

func (h *Admin) resolvePostForSave(c *gin.Context, f postForm, now time.Time) (*model.Post, error) {
	if f.ID > 0 {
		existing, err := h.st.AdminGetPost(c, f.ID)
		if err != nil {
			return nil, errPostNotFound
		}
		if !h.canManagePost(c, existing) {
			return nil, errPostForbidden
		}
		return existing, nil
	}
	id, err := h.st.NextPostID(c)
	if err != nil {
		return nil, err
	}
	return &model.Post{ID: id, PublishedAt: now, AuthorID: currentUserID(c)}, nil
}

func (h *Admin) postEditError(c *gin.Context, errMsg string, f postForm, allCategories []model.Category, selectedCats map[uint]bool) {
	tr := i18n.Get(c)
	data := h.base(c, tr.T("内容管理"))
	data["Error"] = errMsg
	data["PostType"] = f.PostType
	data["AllCategories"] = allCategories
	data["SelectedCats"] = selectedCats
	data["TagsCSV"] = f.Tags
	data["Post"] = &model.Post{
		ID:            f.ID,
		Title:         strings.TrimSpace(f.Title),
		Slug:          strings.TrimSpace(f.Slug),
		ContentMD:     f.ContentMD,
		CustomCSS:     strings.TrimSpace(f.CustomCSS),
		Excerpt:       f.Excerpt,
		PostType:      f.PostType,
		Status:        f.Status,
		CommentStatus: f.CommentStatus,
		MenuOrder:     f.MenuOrder,
		PublishedAt:   parsePublishedAt(f.PublishedAt, h.st.Timezone(c)),
	}
	data["IsEdit"] = f.ID > 0
	c.HTML(http.StatusBadRequest, "admin_post_edit.gohtml", data)
}

func (h *Admin) validateAndCheckPageSlug(c *gin.Context, tr *gettext.Translations, f postForm, p *model.Post, allCategories []model.Category) error {
	if err := validatePageSlugT(tr.T, p.Slug); err != nil {
		h.postEditError(c, err.Error(), f, allCategories, map[uint]bool{})
		return err
	}
	exists, err := h.st.PageSlugExists(c, p.Slug, p.ID)
	if err != nil {
		h.serverError(c, err)
		return err
	}
	if exists {
		h.postEditError(c, tr.T("页面链接 /%s 已存在，请换一个 slug。", p.Slug), f, allCategories, map[uint]bool{})
		return errors.New("page slug exists")
	}
	return nil
}

func (h *Admin) validateAndCheckPostSlug(c *gin.Context, tr *gettext.Translations, f postForm, p *model.Post, allCategories []model.Category) error {
	p.Slug = normalizeTermSlug(p.Slug)
	if p.Slug == "" {
		p.Slug = normalizeTermSlug(p.Title)
	}
	if err := validatePostSlugT(tr.T, p.Slug); err != nil {
		h.postEditError(c, err.Error(), f, allCategories, selectedCats(f.CategoryIDs))
		return err
	}
	exists, err := h.st.PostSlugExists(c, p.Slug, p.ID)
	if err != nil {
		h.serverError(c, err)
		return err
	}
	if exists {
		h.postEditError(c, tr.T("文章 slug %q 已存在，请换一个。", p.Slug), f, allCategories, selectedCats(f.CategoryIDs))
		return errors.New("post slug exists")
	}
	return nil
}

// parseTags 把逗号分隔的标签串拆为去空白、去重的标签名切片。
func parseTags(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' }) {
		name := strings.TrimSpace(part)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func defaultCategorySelection(categories []model.Category) map[uint]bool {
	out := map[uint]bool{}
	if len(categories) == 0 {
		return out
	}
	for _, cat := range categories {
		if cat.Slug == "uncategorized" {
			out[cat.ID] = true
			return out
		}
	}
	out[categories[0].ID] = true
	return out
}

func hasSelectedCategory(selected []uint, categories []model.Category) bool {
	if len(selected) == 0 || len(categories) == 0 {
		return false
	}
	valid := make(map[uint]bool, len(categories))
	for _, cat := range categories {
		valid[cat.ID] = true
	}
	for _, id := range selected {
		if valid[id] {
			return true
		}
	}
	return false
}

// Preview 渲染文章编辑表单为 HTML 片段(后台编辑预览,Ajax)。
func (h *Admin) Preview(c *gin.Context) {
	var f postForm
	if err := c.ShouldBind(&f); err != nil {
		c.String(http.StatusBadRequest, "invalid post form")
		return
	}
	if f.PostType != model.PostTypePage {
		f.PostType = model.PostTypePost
	}
	p, err := h.resolvePostForPreview(c, f, time.Now())
	if err != nil {
		switch err {
		case errPostNotFound:
			h.notFound(c)
		case errPostForbidden:
			c.String(http.StatusForbidden, "Forbidden")
		default:
			h.serverError(c, err)
		}
		return
	}

	html := template.HTML(renderx.RenderMarkdown(p.ContentMD))
	if h.renderer != nil {
		ctx := context.Context(c)
		if h.st != nil {
			if loader, err := h.st.LoadAllCached(c); err == nil && loader != nil {
				ctx = hook.WithDataLoader(ctx, loader)
			}
		}
		html = h.renderer.FilterPostContent(ctx, p)
	}
	if css := renderx.PostCustomCSS(p); css != "" {
		html = css + html
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, string(html))
}

func (h *Admin) resolvePostForPreview(c *gin.Context, f postForm, now time.Time) (*model.Post, error) {
	p, err := h.resolvePostForSave(c, f, now)
	if err != nil {
		return nil, err
	}
	p.Title = strings.TrimSpace(f.Title)
	p.Slug = strings.TrimSpace(f.Slug)
	if f.PostType == model.PostTypePost {
		p.Slug = normalizeTermSlug(p.Slug)
		if p.Slug == "" {
			p.Slug = normalizeTermSlug(p.Title)
		}
	}
	p.ContentMD = f.ContentMD
	p.Content = renderx.RenderMarkdown(f.ContentMD)
	p.ContentFormat = model.FormatMarkdown
	p.Excerpt = f.Excerpt
	p.CustomCSS = strings.TrimSpace(f.CustomCSS)
	p.PostType = f.PostType
	p.Status = f.Status
	p.CommentStatus = f.CommentStatus
	p.MenuOrder = f.MenuOrder
	p.ModifiedAt = now
	if publishedAt := parsePublishedAt(f.PublishedAt, h.st.Timezone(c)); !publishedAt.IsZero() {
		p.PublishedAt = publishedAt
	}
	return p, nil
}

// DeletePost 删除文章/页面。
func (h *Admin) DeletePost(c *gin.Context) {
	id, err := parseUintParam(c.Param("id"))
	if err != nil {
		h.notFound(c)
		return
	}
	p, err := h.st.AdminGetPost(c, id)
	if err != nil {
		h.notFound(c)
		return
	}
	if !h.canManagePost(c, p) {
		c.String(http.StatusForbidden, "Forbidden")
		return
	}
	if err := h.st.DeletePost(c, id); err != nil {
		h.serverError(c, err)
		return
	}
	if p.PostType == model.PostTypePage {
		c.Redirect(http.StatusSeeOther, "/admin/posts?type=page")
	} else {
		c.Redirect(http.StatusSeeOther, "/admin/posts")
	}
}

var pageSlugReserved = map[string]bool{
	"admin":   true,
	"feed":    true,
	"healthz": true,
	"metrics": true,
	"search":  true,
}

var pageSlugAllowedRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func validatePageSlug(slug string) error {
	return validatePageSlugT(func(msgID string, args ...any) string { return fmt.Sprintf(msgID, args...) }, slug)
}

func validatePageSlugT(tr func(string, ...any) string, slug string) error {
	syncPostPermalink(context.Background(), nil)
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return errors.New(tr(gettext.Mark.T("页面 slug 不能为空")))
	}
	if strings.ContainsRune(slug, '/') {
		return errors.New(tr(gettext.Mark.T("页面 slug 只能是单段路径，不能包含 /")))
	}
	if strings.ContainsAny(slug, "?# \t\r\n") {
		return errors.New(tr(gettext.Mark.T("页面 slug 不能包含空白、? 或 #")))
	}
	if slug == "." || slug == ".." {
		return errors.New(tr(gettext.Mark.T("页面 slug 非法")))
	}
	if !pageSlugAllowedRe.MatchString(slug) {
		return errors.New(tr(gettext.Mark.T("页面 slug 仅支持字母、数字、点、下划线和连字符，且需以字母或数字开头")))
	}
	if _, ok := permalink.ParsePostPath("/" + slug); ok {
		return errors.New(tr(gettext.Mark.T("页面 slug 不能与文章永久链接格式冲突")))
	}
	if pageSlugReserved[strings.ToLower(slug)] {
		return errors.New(tr(gettext.Mark.T("页面 slug %q 为保留路由，请换一个"), slug))
	}
	return nil
}

func validatePostSlugT(tr func(string, ...any) string, slug string) error {
	if !permalink.CurrentPatternUsesToken("postname") {
		return nil
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return errors.New(tr(gettext.Mark.T("当前固定链接结构使用了 %postname%，文章 slug 不能为空")))
	}
	if strings.ContainsRune(slug, '/') || strings.ContainsAny(slug, "?# \t\r\n") {
		return errors.New(tr(gettext.Mark.T("文章 slug 不能包含 /、空白、? 或 #")))
	}
	if slug == "." || slug == ".." {
		return errors.New(tr(gettext.Mark.T("文章 slug 非法")))
	}
	if pageSlugReserved[strings.ToLower(slug)] {
		return errors.New(tr(gettext.Mark.T("文章 slug %q 为保留路由，请换一个"), slug))
	}
	return nil
}

func selectedCats(ids []uint) map[uint]bool {
	out := make(map[uint]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func parsePublishedAt(s string, loc *time.Location) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", s, loc)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
