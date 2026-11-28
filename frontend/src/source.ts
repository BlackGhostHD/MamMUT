// Turn a repository URL plus a commit into a clickable source location for the
// hosts this tool commonly sees. Unknown hosts return null rather than guessing.
export function sourceUrl(
  repoUrl: string,
  commit: string,
  path: string,
  line?: number,
  endLine?: number,
): string | null {
  try {
    const url = new URL(repoUrl)
    const host = url.hostname.toLowerCase()
    const repo = url.pathname.replace(/\/+$/, '').replace(/\.git$/, '')
    const file = path.split('/').map(encodeURIComponent).join('/')
    const start = line && line > 0 ? line : undefined
    const end = start && endLine && endLine > start ? endLine : start

    if (host === 'github.com' || host.endsWith('.github.com')) {
      const anchor = start ? `#L${start}${end !== start ? `-L${end}` : ''}` : ''
      return `${url.origin}${repo}/blob/${commit}/${file}${anchor}`
    }
    if (host === 'gitlab.com' || host.endsWith('.gitlab.com')) {
      const anchor = start ? `#L${start}${end !== start ? `-${end}` : ''}` : ''
      return `${url.origin}${repo}/-/blob/${commit}/${file}${anchor}`
    }
    if (host === 'bitbucket.org' || host.endsWith('.bitbucket.org')) {
      const anchor = start ? `#lines-${start}${end !== start ? `:${end}` : ''}` : ''
      return `${url.origin}${repo}/src/${commit}/${file}${anchor}`
    }
    if (host === 'codeberg.org' || host.endsWith('.codeberg.org')) {
      const anchor = start ? `#L${start}${end !== start ? `-L${end}` : ''}` : ''
      return `${url.origin}${repo}/src/commit/${commit}/${file}${anchor}`
    }
  } catch {
    return null
  }
  return null
}
