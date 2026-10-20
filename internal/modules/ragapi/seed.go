package ragapi

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在一律不动。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragapi:list", Type: "menu", Title: "ragapi.menu", Icon: "KeyRound", Path: "/ragapi",
			Component: "ragapi/RagapiPage", Perm: "ragapi:list", Sort: 110, KeepAlive: true},
		{Parent: "ragapi:list", Code: "ragapi:edit", Type: "button", Title: "common.edit", Perm: "ragapi:edit", Sort: 10},
		{Parent: "ragapi:list", Code: "ragapi:delete", Type: "button", Title: "common.delete", Perm: "ragapi:delete", Sort: 20},
	})
	return err
}
