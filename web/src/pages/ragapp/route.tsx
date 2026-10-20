import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragapp',
    component: lazy(() => import('./RagappPage')),
    perm: 'ragapp:list',
    menu: { title: 'ragapp.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
