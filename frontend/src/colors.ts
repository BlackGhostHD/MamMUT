const PASTELS: string[] = [
  '#8fa7b8',
  '#c49b91',
  '#93ad93',
  '#c6b17d',
  '#9e95b9',
  '#83b2ad',
  '#b89d93',
  '#a8ad80',
  '#ae9aab',
  '#8aa6a1',
  '#b4a98f',
  '#9aafc0',
]

const TE_COLORS: string[] = [
  '#ff5c35',
  '#ffc400',
  '#27b3a3',
  '#4d7cff',
  '#ff7bac',
  '#7ac943',
  '#ff9f1c',
  '#8c54ff',
  '#00b8d9',
  '#f25f5c',
  '#b5b800',
  '#00a6a6',
]

const BLUEPRINT_COLORS: string[] = [
  '#5ee7ff',
  '#ffd166',
  '#7cf2b0',
  '#ff9f7a',
  '#b3a1ff',
  '#63c7ff',
  '#ffb3d9',
  '#c3f584',
  '#ffc2a1',
  '#8be9fd',
  '#f2ff8a',
  '#9db8ff',
]

function paletteForTheme(): string[] {
  if (typeof document === 'undefined') return PASTELS
  if (document.documentElement.dataset.theme === 'te') return TE_COLORS
  if (document.documentElement.dataset.theme === 'blueprint') return BLUEPRINT_COLORS
  return PASTELS
}

export function pastelAt(index: number): string {
  const palette = paletteForTheme()
  return palette[index % palette.length]
}

export function communityColor(community: number): string {
  if (community < 0) return '#a9a49b'
  const palette = paletteForTheme()
  return palette[community % palette.length]
}
