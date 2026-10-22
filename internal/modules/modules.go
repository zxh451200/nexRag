// Package modules 汇总业务模块。每个业务模块在自己包的 init() 里调用 core.RegisterBuiltin，
// 标记行之间的空导入由 `nexadmin add module` 维护，请勿手改；cmd/server/main.go 已空导入本包。
package modules

import (
	// nexadmin:modules:begin
	_ "nextrag--git/internal/modules/example"
	_ "nextrag--git/internal/modules/ragagent"
	_ "nextrag--git/internal/modules/ragapi"
	_ "nextrag--git/internal/modules/ragapp"
	_ "nextrag--git/internal/modules/ragchannel"
	_ "nextrag--git/internal/modules/ragchat"
	_ "nextrag--git/internal/modules/ragdashboard"
	_ "nextrag--git/internal/modules/ragdoc"
	_ "nextrag--git/internal/modules/ragkb"
	_ "nextrag--git/internal/modules/ragmodel"
	_ "nextrag--git/internal/modules/ragops"
	_ "nextrag--git/internal/modules/ragorch"
	_ "nextrag--git/internal/modules/ragvoice"
	// nexadmin:modules:end
)
