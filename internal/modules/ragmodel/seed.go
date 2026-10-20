package ragmodel

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在（哪怕被改过）一律不动。
// 新增的菜单超管默认可见，普通角色需要到「角色管理」里分配。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragmodel:list", Type: "menu", Title: "ragmodel.menu", Icon: "FileText", Path: "/ragmodel",
			Component: "ragmodel/RagmodelPage", Perm: "ragmodel:list", Sort: 100, KeepAlive: true},
		{Parent: "ragmodel:list", Code: "ragmodel:edit", Type: "button", Title: "common.edit", Perm: "ragmodel:edit", Sort: 10},
		{Parent: "ragmodel:list", Code: "ragmodel:delete", Type: "button", Title: "common.delete", Perm: "ragmodel:delete", Sort: 20},
	})
	return err
}
