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

const HIGH_CONTRAST_COLORS: string[] = [
  '#8cf7ff',
  '#ffe36e',
  '#8dffb0',
  '#ffb38f',
  '#d8c4ff',
  '#a8ddff',
  '#ffc4e8',
  '#d9ff9c',
  '#ffe0c4',
  '#b8fbff',
  '#f4ffad',
  '#c4d4ff',
]

function paletteForTheme(): string[] {
  if (typeof document === 'undefined') return BLUEPRINT_COLORS
  if (document.documentElement.dataset.contrast === 'high') return HIGH_CONTRAST_COLORS
  return BLUEPRINT_COLORS
}

export function pastelAt(index: number): string {
  const palette = paletteForTheme()
  return palette[index % palette.length]
}

export function communityColor(community: number): string {
  if (community < 0) return '#b8eaff'
  const palette = paletteForTheme()
  return palette[community % palette.length]
}
