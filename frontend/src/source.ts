// Turn a repository URL plus a commit into a clickable source location for the
// hosts this tool commonly sees. Unknown hosts return null rather than guessing.
export function sourceUrl(
  repoUrl: string,
  commit: string,
  path: string,
  line?: number,
): string | null {
  try {
    const url = new URL(repoUrl)
    const host = url.hostname.toLowerCase()
    const repo = url.pathname.replace(/\/+$/, '').replace(/\.git$/, '')
    const file = path.split('/').map(encodeURIComponent).join('/')
    const lineSuffix = line && line > 0 ? `#L${line}` : ''

    if (host === 'github.com' || host.endsWith('.github.com')) {
      return `${url.origin}${repo}/blob/${commit}/${file}${lineSuffix}`
    }
    if (host === 'gitlab.com' || host.endsWith('.gitlab.com')) {
      return `${url.origin}${repo}/-/blob/${commit}/${file}${lineSuffix}`
    }
    if (host === 'bitbucket.org' || host.endsWith('.bitbucket.org')) {
      return `${url.origin}${repo}/src/${commit}/${file}${line ? `#lines-${line}` : ''}`
    }
    if (host === 'codeberg.org' || host.endsWith('.codeberg.org')) {
      return `${url.origin}${repo}/src/commit/${commit}/${file}${lineSuffix}`
    }
  } catch {
    return null
  }
  return null
}
