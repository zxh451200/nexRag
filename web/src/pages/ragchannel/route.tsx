import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragchannel',
    component: lazy(() => import('./RagchannelPage')),
    perm: 'ragchannel:list',
    menu: { title: 'ragchannel.menu', icon: 'MessageSquare', order: 130, group: 'content' },
  },
]