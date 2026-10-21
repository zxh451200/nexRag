import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragmemory',
    component: lazy(() => import('./RagmemoryPage')),
    perm: 'ragchat:list',
    menu: { title: 'ragmemory.menu', icon: 'FileText', order: 140, group: 'content' },
  },
]
