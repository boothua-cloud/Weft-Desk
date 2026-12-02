// 助手回答的 Markdown 渲染。
//
// 为什么自己写：模型输出的是 Markdown（`**结论**`、``` 代码块、`-` 列表），
// 直接塞进气泡里满屏星号和反引号。引一个 marked 再加一层 DOMPurify 能做，
// 但那是两个依赖加一份体积，而我们只需要模型实际会用的那几种。
//
// 安全性靠顺序保证：**先整体转义，再套标签**。原文里的 `<script>` 在第一步
// 就变成了 `&lt;script&gt;`，后面加的全是我们自己写的固定标签，不存在把
// 模型输出当 HTML 执行的可能。链接只放行 http/https，其他一律当文字。

const escape = (s: string) =>
  s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')

// 行内标记。code 先抠出来换成占位符，否则里面的 * 和 _ 会被当成强调。
function inline(src: string): string {
  const codes: string[] = []
  let s = escape(src)
  s = s.replace(/`([^`\n]+)`/g, (_m, c: string) => {
    codes.push(c)
    return `\u0000${codes.length - 1}\u0000`
  })
  // 加粗要在斜体前面：**x** 会被单星号规则吃掉
  s = s.replace(/\*\*([^\n*][^\n]*?)\*\*/g, '<strong>$1</strong>')
  s = s.replace(/__([^\n_][^\n]*?)__/g, '<strong>$1</strong>')
  s = s.replace(/(^|[\s（(])\*([^\n*]+?)\*(?=$|[\s，。、；：）),.!?])/g, '$1<em>$2</em>')
  s = s.replace(/~~([^\n]+?)~~/g, '<del>$1</del>')
  // 链接：只认 http/https，其他协议（file、javascript）当普通文字
  s = s.replace(/\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)/g,
    '<a href="$2" target="_blank" rel="noreferrer">$1</a>')
  // 裸地址也点得动，但不要把已经是 href/文字里的再包一层
  s = s.replace(/(^|[\s（(])(https?:\/\/[^\s<>"'）)]+)/g,
    '$1<a href="$2" target="_blank" rel="noreferrer">$2</a>')
  s = s.replace(/\u0000(\d+)\u0000/g, (_m, i: string) => `<code>${codes[Number(i)]}</code>`)
  return s
}

const LIST_RE = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/
const FENCE_RE = /^\s*(```|~~~)\s*([\w+#.-]*)\s*$/
const HEAD_RE = /^(#{1,6})\s+(.*)$/
const HR_RE = /^\s*([-*_])\s*(?:\1\s*){2,}$/
const QUOTE_RE = /^\s*>\s?(.*)$/

// 表格分隔行：| --- | :--: |
const isTableSep = (line: string) =>
  /\|/.test(line) && /^[\s|:-]+$/.test(line) && /-/.test(line)

export function mdToHtml(src: string | null | undefined): string {
  const lines = String(src ?? '').replace(/\r\n?/g, '\n').split('\n')
  const out: string[] = []
  let i = 0

  while (i < lines.length) {
    const line = lines[i]

    // 空行：段落分隔，不产生元素
    if (!line.trim()) { i++; continue }

    // 代码块：原样保留缩进和空格，只做转义
    const fence = FENCE_RE.exec(line)
    if (fence) {
      const mark = fence[1]
      const lang = fence[2] || ''
      i++
      const buf: string[] = []
      while (i < lines.length && !new RegExp(`^\\s*${mark}`).test(lines[i])) {
        buf.push(lines[i]); i++
      }
      i++ // 跳过收尾的 ```
      out.push(
        `<div class="md-code">${lang ? `<span class="md-code-lang">${escape(lang)}</span>` : ''}` +
        `<pre><code>${escape(buf.join('\n'))}</code></pre></div>`)
      continue
    }

    const head = HEAD_RE.exec(line)
    if (head) {
      const lv = Math.min(head[1].length + 2, 5) // 抽屉里不需要 28px 的 H1
      out.push(`<h${lv}>${inline(head[2].trim())}</h${lv}>`)
      i++
      continue
    }

    if (HR_RE.test(line)) { out.push('<hr />'); i++; continue }

    // 引用
    if (QUOTE_RE.test(line)) {
      const buf: string[] = []
      while (i < lines.length && QUOTE_RE.test(lines[i])) {
        buf.push(QUOTE_RE.exec(lines[i])![1]); i++
      }
      out.push(`<blockquote>${blocks(buf.join('\n'))}</blockquote>`)
      continue
    }

    // 表格：第一行有 |，第二行是分隔行
    if (line.includes('|') && i + 1 < lines.length && isTableSep(lines[i + 1])) {
      const cells = (l: string) => l.trim().replace(/^\||\|$/g, '').split('|').map(c => c.trim())
      const head = cells(line)
      i += 2
      const rows: string[][] = []
      while (i < lines.length && lines[i].includes('|') && lines[i].trim()) {
        rows.push(cells(lines[i])); i++
      }
      out.push('<div class="md-table"><table><thead><tr>' +
        head.map(c => `<th>${inline(c)}</th>`).join('') + '</tr></thead><tbody>' +
        rows.map(r => '<tr>' + r.map(c => `<td>${inline(c)}</td>`).join('') + '</tr>').join('') +
        '</tbody></table></div>')
      continue
    }

    // 列表（支持一层缩进嵌套）。项内换行并入同一项，不另起段落。
    if (LIST_RE.test(line)) {
      const ordered = /^\d/.test(LIST_RE.exec(line)![2])
      const items: { text: string[]; sub: string[] }[] = []
      const baseIndent = LIST_RE.exec(line)![1].length
      while (i < lines.length) {
        const m = LIST_RE.exec(lines[i])
        if (m) {
          if (m[1].length > baseIndent && items.length) {
            items[items.length - 1].sub.push(m[3])
          } else if (m[1].length >= baseIndent) {
            items.push({ text: [m[3]], sub: [] })
          } else break
          i++
          continue
        }
        // 缩进的续行归到上一项
        if (lines[i].trim() && /^\s{2,}/.test(lines[i]) && items.length) {
          const last = items[items.length - 1]
          if (last.sub.length) last.sub[last.sub.length - 1] += ' ' + lines[i].trim()
          else last.text.push(lines[i].trim())
          i++
          continue
        }
        break
      }
      const tag = ordered ? 'ol' : 'ul'
      out.push(`<${tag}>` + items.map(it =>
        `<li>${it.text.map(inline).join('<br />')}` +
        (it.sub.length ? `<ul>${it.sub.map(x => `<li>${inline(x)}</li>`).join('')}</ul>` : '') +
        '</li>').join('') + `</${tag}>`)
      continue
    }

    // 普通段落：连续的非空行合成一段，行内换行保留成 <br>
    const buf: string[] = []
    while (i < lines.length && lines[i].trim() &&
      !FENCE_RE.test(lines[i]) && !HEAD_RE.test(lines[i]) &&
      !LIST_RE.test(lines[i]) && !QUOTE_RE.test(lines[i]) && !HR_RE.test(lines[i])) {
      // 表格开头也要断开
      if (lines[i].includes('|') && i + 1 < lines.length && isTableSep(lines[i + 1])) break
      buf.push(lines[i]); i++
    }
    out.push(`<p>${buf.map(inline).join('<br />')}</p>`)
  }

  return out.join('')
}

// 引用块里允许再放列表，递归一次就够
function blocks(src: string): string {
  return mdToHtml(src)
}
