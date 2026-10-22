//go:build !unix

package ragdashboard

// diskTotal 在非 unix 系统上取不到磁盘总量，返回 0（前端显示 used / 0 GB）。
func diskTotal(string) uint64 { return 0 }
