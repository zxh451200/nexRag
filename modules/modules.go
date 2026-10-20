// Package modules 汇总框架内置模块。每个内置模块在自己的 init() 里调用 core.RegisterBuiltin，
// 并在此文件加一行空导入，例如：
//
//	_ "nexadmin/modules/system/user"
//
// 这样 core 不需要反向依赖 modules（避免循环引用），main.go 也不用改。
package modules

import (
	_ "nextrag--git/modules/about"
	_ "nextrag--git/modules/ai"
	_ "nextrag--git/modules/apimonitor"
	_ "nextrag--git/modules/cachemonitor"
	_ "nextrag--git/modules/clienterror"
	_ "nextrag--git/modules/dashboard"
	_ "nextrag--git/modules/exportcenter"
	_ "nextrag--git/modules/file"
	_ "nextrag--git/modules/log"
	_ "nextrag--git/modules/message"
	_ "nextrag--git/modules/notice"
	_ "nextrag--git/modules/online"
	_ "nextrag--git/modules/openapi"
	_ "nextrag--git/modules/plugin"
	_ "nextrag--git/modules/profile"
	_ "nextrag--git/modules/recycle"
	_ "nextrag--git/modules/region"
	_ "nextrag--git/modules/servermonitor"
	_ "nextrag--git/modules/sso"
	_ "nextrag--git/modules/system/backup"
	_ "nextrag--git/modules/system/config"
	_ "nextrag--git/modules/system/dept"
	_ "nextrag--git/modules/system/dict"
	_ "nextrag--git/modules/system/menu"
	_ "nextrag--git/modules/system/post"
	_ "nextrag--git/modules/system/role"
	_ "nextrag--git/modules/system/tenant"
	_ "nextrag--git/modules/system/user"
)
