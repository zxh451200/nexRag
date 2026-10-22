import { memo } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import rehypeKatex from 'rehype-katex'
import rehypeSanitize from 'rehype-sanitize'
import rehypeHighlight from 'rehype-highlight'
import 'katex/dist/katex.min.css'
import { cn } from '@/lib/utils'
import Mermaid from './Mermaid'

// AI 回答的 Markdown 渲染：GFM（表格 / 任务列表 / 删除线）+ KaTeX 公式 + 代码语法高亮 + Mermaid 图表。
// 顺序：先 rehype-sanitize 净化，再由 rehype-highlight 上色、rehype-katex 渲染公式（二者输出可信，故置于净化之后）。
const components: Components = {
  code(props) {
    const { children, className, node, ...rest } = props
    void node
    const lang = /language-(\w+)/.exec(className || '')
    if (lang && lang[1] === 'mermaid') {
      return <Mermaid code={String(children).replace(/\n$/, '')} />
    }
    return <code className={className} {...rest}>{children}</code>
  },
}

function MarkdownImpl({ content, className }: { content: string; className?: string }) {
  return (
    <div
      className={cn(
        'break-words text-sm',
        '[&_a]:text-primary [&_a]:underline',
        '[&_blockquote]:border-s-2 [&_blockquote]:border-border [&_blockquote]:ps-3 [&_blockquote]:text-muted-foreground',
        '[&_code]:rounded [&_code]:bg-background/60 [&_code]:px-1',
        '[&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:bg-background/60 [&_pre]:p-2',
        '[&_table]:w-full [&_td]:border [&_td]:border-border [&_td]:p-1 [&_th]:border [&_th]:border-border [&_th]:p-1',
        '[&_ol]:list-decimal [&_ol]:ps-5 [&_ul]:list-disc [&_ul]:ps-5',
        className,
      )}
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkMath]}
        rehypePlugins={[rehypeSanitize, rehypeHighlight, rehypeKatex]}
        components={components}
      >
        {content}
      </ReactMarkdown>
    </div>
  )
}

const Markdown = memo(MarkdownImpl)
export default Markdown
