package ragkb

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在（哪怕被改过）一律不动。
// 新增的菜单超管默认可见，普通角色需要到「角色管理」里分配。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragkb:list", Type: "menu", Title: "ragkb.menu", Icon: "FileText", Path: "/ragkb",
			Component: "ragkb/RagkbPage", Perm: "ragkb:list", Sort: 100, KeepAlive: true},
		{Parent: "ragkb:list", Code: "ragkb:edit", Type: "button", Title: "common.edit", Perm: "ragkb:edit", Sort: 10},
		{Parent: "ragkb:list", Code: "ragkb:delete", Type: "button", Title: "common.delete", Perm: "ragkb:delete", Sort: 20},
	})
	return err
}
