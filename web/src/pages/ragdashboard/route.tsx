import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

// 与框架内置工作台声明相同的 path（'dashboard'）：pages > 框架，整页覆盖。
// 页面改用用户区替代模块 GET /dashboard/ragstats（列名正确，未读/待办/操作类型不再恒 0）。
export const routes: ModuleRoute[] = [
  {
    path: 'dashboard',
    component: lazy(() => import('./DashboardPage')),
    menu: { title: 'dashboard.menu', icon: 'LayoutDashboard', order: 0, group: 'dashboard' },
  },
]
