import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragchat',
    component: lazy(() => import('./RagchatPage')),
    perm: 'ragchat:list',
    menu: { title: 'ragchat.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
