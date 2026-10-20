package ragagent

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在一律不动。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragagent:list", Type: "menu", Title: "ragagent.menu", Icon: "Bot", Path: "/ragagent",
			Component: "ragagent/RagagentPage", Perm: "ragagent:list", Sort: 90, KeepAlive: true},
		{Parent: "ragagent:list", Code: "ragagent:edit", Type: "button", Title: "common.edit", Perm: "ragagent:edit", Sort: 10},
		{Parent: "ragagent:list", Code: "ragagent:delete", Type: "button", Title: "common.delete", Perm: "ragagent:delete", Sort: 20},
	})
	return err
}
