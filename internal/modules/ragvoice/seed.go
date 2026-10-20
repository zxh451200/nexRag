package ragvoice

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在一律不动。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragvoice:list", Type: "menu", Title: "ragvoice.menu", Icon: "Mic", Path: "/ragvoice",
			Component: "ragvoice/RagvoicePage", Perm: "ragvoice:list", Sort: 140, KeepAlive: true},
		{Parent: "ragvoice:list", Code: "ragvoice:edit", Type: "button", Title: "common.edit", Perm: "ragvoice:edit", Sort: 10},
		{Parent: "ragvoice:list", Code: "ragvoice:delete", Type: "button", Title: "common.delete", Perm: "ragvoice:delete", Sort: 20},
	})
	return err
}
