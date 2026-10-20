package ragorch

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在（哪怕被改过）一律不动。
// 新增的菜单超管默认可见，普通角色需要到「角色管理」里分配。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragorch:list", Type: "menu", Title: "ragorch.menu", Icon: "FileText", Path: "/ragorch",
			Component: "ragorch/RagorchPage", Perm: "ragorch:list", Sort: 100, KeepAlive: true},
		{Parent: "ragorch:list", Code: "ragorch:edit", Type: "button", Title: "common.edit", Perm: "ragorch:edit", Sort: 10},
		{Parent: "ragorch:list", Code: "ragorch:delete", Type: "button", Title: "common.delete", Perm: "ragorch:delete", Sort: 20},
	})
	return err
}
