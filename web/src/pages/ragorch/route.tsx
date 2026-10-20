import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragorch',
    component: lazy(() => import('./RagorchPage')),
    perm: 'ragorch:list',
    menu: { title: 'ragorch.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
