package ragchannel

import (
	"gorm.io/gorm"

	"nextrag--git/core/seed"
)

// seedMenus 补齐菜单与按钮权限：按业务键 code 匹配，不存在才插入，已存在一律不动。
func seedMenus(db *gorm.DB) error {
	_, err := seed.Menus(db, []seed.MenuItem{
		{Code: "ragchannel:list", Type: "menu", Title: "ragchannel.menu", Icon: "MessageSquare", Path: "/ragchannel",
			Component: "ragchannel/RagchannelPage", Perm: "ragchannel:list", Sort: 130, KeepAlive: true},
		{Parent: "ragchannel:list", Code: "ragchannel:edit", Type: "button", Title: "common.edit", Perm: "ragchannel:edit", Sort: 10},
		{Parent: "ragchannel:list", Code: "ragchannel:delete", Type: "button", Title: "common.delete", Perm: "ragchannel:delete", Sort: 20},
	})
	return err
}
