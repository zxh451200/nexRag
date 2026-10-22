import { useEffect, useRef, useState } from 'react'

// 懒加载 mermaid（大依赖，仅当回答里出现 ```mermaid 代码块时才加载，主包不受影响）。
type MermaidApi = {
  initialize: (cfg: Record<string, unknown>) => void
  render: (id: string, text: string) => Promise<{ svg: string }>
}
let mermaidPromise: Promise<MermaidApi> | null = null
function loadMermaid(): Promise<MermaidApi> {
  if (!mermaidPromise) {
    mermaidPromise = import('mermaid').then((m) => {
      const api = m.default as unknown as MermaidApi
      const dark = typeof document !== 'undefined' && document.documentElement.classList.contains('dark')
      api.initialize({ startOnLoad: false, securityLevel: 'strict', theme: dark ? 'dark' : 'default' })
      return api
    })
  }
  return mermaidPromise
}

// 渲染 ```mermaid 代码块为 SVG 图；securityLevel=strict 由 mermaid 内部消毒标签，失败则降级为文本提示。
export default function Mermaid({ code }: { code: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let alive = true
    loadMermaid()
      .then((api) => api.render('mmd-' + Math.random().toString(36).slice(2), code))
      .then((out) => { if (alive && ref.current) ref.current.innerHTML = out.svg })
      .catch((e) => { if (alive) setError(String((e && e.message) || e)) })
    return () => { alive = false }
  }, [code])
  if (error) {
    return <pre className="overflow-x-auto rounded-md bg-background/60 p-2 text-xs text-destructive">{'Mermaid 渲染失败：' + error}</pre>
  }
  return <div ref={ref} className="my-2 flex justify-center overflow-x-auto [&_svg]:max-w-full" />
}
