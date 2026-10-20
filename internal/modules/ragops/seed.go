package ragops

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在一律不动。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragops:list", Type: "menu", Title: "ragops.menu", Icon: "Activity", Path: "/ragops",
			Component: "ragops/RagopsPage", Perm: "ragops:list", Sort: 80, KeepAlive: true},
		{Parent: "ragops:list", Code: "ragops:edit", Type: "button", Title: "common.edit", Perm: "ragops:edit", Sort: 10},
		{Parent: "ragops:list", Code: "ragops:delete", Type: "button", Title: "common.delete", Perm: "ragops:delete", Sort: 20},
	})
	return err
}
