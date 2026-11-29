import type { AnalyzeResult } from './api/client'

export type RankableFinding = AnalyzeResult['lint']['findings'][number]

const TEST_SEGMENTS: Record<string, true> = {
  test: true,
  tests: true,
  __tests__: true,
  spec: true,
  specs: true,
  __specs__: true,
  testdata: true,
  'test-data': true,
  fixtures: true,
  __fixtures__: true,
  e2e: true,
  cypress: true,
  playwright: true,
  test_utils: true,
  'test-utils': true,
  testing: true,
  mocks: true,
  __mocks__: true,
}

const GENERATED_SEGMENTS: Record<string, true> = {
  node_modules: true,
  vendor: true,
  dist: true,
  build: true,
  target: true,
  third_party: true,
  'third-party': true,
  __pycache__: true,
  generated: true,
  __generated__: true,
  gen: true,
  out: true,
  coverage: true,
  '.next': true,
  '.nuxt': true,
  '.gradle': true,
}

const EXAMPLE_SEGMENTS: Record<string, true> = {
  example: true,
  examples: true,
  sample: true,
  samples: true,
  demo: true,
  demos: true,
  playground: true,
  benchmark: true,
  benchmarks: true,
}

const TOOLING_SEGMENTS: Record<string, true> = {
  scripts: true,
  supporting_scripts: true,
}

const GENERATED_BASENAMES: Record<string, true> = {
  gradlew: true,
  'gradlew.bat': true,
  'parser.c': true,
  'parser.h': true,
  'binding.c': true,
  'binding.cc': true,
}

const TEST_SUFFIX_RE =
  /(^test_.*\.py$|.*_test\.py$|.*_test\.go$|.*\.test\.[cm]?[jt]sx?$|.*\.spec\.[cm]?[jt]sx?$|(^|.*\/)(test|tests|it)\.java$|.*_spec\.rb$)/i

function segments(path: string): string[] {
  return path.toLowerCase().split('/').filter(Boolean)
}

export function isTestPath(path: string): boolean {
  const parts = segments(path)
  return parts.some((part) => Object.hasOwn(TEST_SEGMENTS, part)) || TEST_SUFFIX_RE.test(path)
}

export function isGeneratedPath(path: string): boolean {
  const lower = path.toLowerCase()
  const parts = segments(path)
  const base = parts[parts.length - 1] ?? ''
  if (parts.some((part) => Object.hasOwn(GENERATED_SEGMENTS, part))) return true
  if (Object.hasOwn(GENERATED_BASENAMES, base)) return true
  if (/\.(min|generated|g|freezed)\.(js|css|mjs|cjs|cs|dart)$/.test(base)) return true
  if (lower.startsWith('src/') && (base === 'parser.c' || base === 'parser.h')) return true
  if (lower.includes('/tree_sitter/') || lower.startsWith('tree_sitter/')) return true
  return false
}

export function isExamplePath(path: string): boolean {
  return segments(path).some((part) => Object.hasOwn(EXAMPLE_SEGMENTS, part))
}

export function isToolingPath(path: string): boolean {
  return segments(path).some((part) => Object.hasOwn(TOOLING_SEGMENTS, part))
}

export function isSuppressedPath(path: string): boolean {
  return isTestPath(path) || isGeneratedPath(path) || isExamplePath(path) || isToolingPath(path)
}

function isIntentionalEval(finding: RankableFinding): boolean {
  const rule = finding.rule_id.toLowerCase()
  const path = finding.path.toLowerCase()
  const base = path.split('/').pop() ?? ''
  if (
    rule.includes('bash-eval') &&
    (base === 'gradlew' || base === 'gradlew.bat' || path.includes('gradle/wrapper'))
  ) {
    return true
  }
  if (
    rule.includes('script-engine-eval') &&
    (path.includes('/scripting/') || /script(evaluator|utils|template|engine)/.test(base))
  ) {
    return true
  }
  if (
    rule.includes('python-eval') &&
    (base === 'shell.py' ||
      base === 'manage.py' ||
      base === 'console.py' ||
      base === 'questioner.py' ||
      path.startsWith('scripts/') ||
      path.includes('/scripts/') ||
      path.includes('/management/commands/'))
  ) {
    return true
  }
  return false
}

export function isRankableFinding(finding: RankableFinding): boolean {
  return !isSuppressedPath(finding.path) && !isIntentionalEval(finding)
}
