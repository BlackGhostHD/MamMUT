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

export function pastelAt(index: number): string {
  return PASTELS[index % PASTELS.length]
}

export function communityColor(community: number): string {
  if (community < 0) return '#a9a49b'
  return PASTELS[community % PASTELS.length]
}
