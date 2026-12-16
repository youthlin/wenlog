package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/youthlin/wenlog/internal/consts"
	"github.com/youthlin/wenlog/internal/i18n"
	"github.com/youthlin/wenlog/internal/timezone"
)

func (h *Admin) SaveTimezoneSettings(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("site_timezone"))
	loc, err := timezone.Parse(name)
	if err != nil {
		data := h.settingsDataForSection(c, "general")
		data["Error"] = i18n.Get(c).T("无效的时区，请填写 IANA 时区名称，例如 Asia/Shanghai。")
		data["SiteTimezoneValue"] = name
		c.HTML(http.StatusBadRequest, "admin_settings.gohtml", data)
		return
	}
	if err := h.st.SetSetting(c, consts.SettingsSiteTimezone, loc.String()); err != nil {
		h.serverError(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, settingsRedirectURL("general", "timezone-saved"))
}
