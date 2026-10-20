package ragapp

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在一律不动。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragapp:list", Type: "menu", Title: "ragapp.menu", Icon: "Sparkles", Path: "/ragapp",
			Component: "ragapp/RagappPage", Perm: "ragapp:list", Sort: 100, KeepAlive: true},
		{Parent: "ragapp:list", Code: "ragapp:edit", Type: "button", Title: "common.edit", Perm: "ragapp:edit", Sort: 10},
		{Parent: "ragapp:list", Code: "ragapp:delete", Type: "button", Title: "common.delete", Perm: "ragapp:delete", Sort: 20},
	})
	return err
}
