import { useQuery } from '@tanstack/react-query'
import { api } from '@/framework/request/http'

export interface StatValue {
  value: number
  delta?: number
}

export interface DashboardStats {
  users: StatValue
  todayLogin: StatValue
  unreadMessages: StatValue
  storage: { usedGb: number; totalGb: number; percent: number; delta?: number }
  loginTrend: Array<{ date: string; logins: number; failures: number }>
  requestTrend: Array<{ date: string; requests: number; errors: number }>
  operTypes: Array<{ type: string; value: number }>
  todos: Array<{ id: string; kind: 'message' | 'notice'; title: string; time: string }>
  recentNotices: Array<{ id: string; title: string; type: string; level: string; publishAt: string }>
}

// 走用户区替代模块（internal/modules/ragdashboard）：框架内置 /dashboard/stats 的原生 SQL
// 列名与框架迁移不一致（sys_message.read_at、sys_oper_log.type），未读/待办/操作类型恒为 0。
export function useDashboardStats() {
  return useQuery({ queryKey: ['dashboard', 'stats'], queryFn: () => api.get<DashboardStats>('/dashboard/ragstats') })
}
