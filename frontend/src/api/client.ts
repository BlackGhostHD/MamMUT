import createClient from 'openapi-fetch'
import type { paths } from './schema'

export const api = createClient<paths>({ baseUrl: '' })

type AnalyzeResponses = paths['/api/analyze']['post']['responses']
export type AnalyzeResult = AnalyzeResponses[200]['content']['application/json']
export type LanguageStats = AnalyzeResult['languages'][number]
export type FileStats = AnalyzeResult['files'][number]
export type CodeGraph = AnalyzeResult['graph']
export type GraphNode = CodeGraph['nodes'][number]
export type GraphEdge = CodeGraph['edges'][number]
export type Community = CodeGraph['communities'][number]
export type LintReport = AnalyzeResult['lint']
export type LintFinding = LintReport['findings'][number]
export type LintRuleCount = LintReport['rules'][number]

export type AnalyzeJob =
  paths['/api/analyze/jobs/{id}']['get']['responses'][200]['content']['application/json']

export function startAnalysis(repoUrl: string) {
  return api.POST('/api/analyze/jobs', {
    body: { repo_url: repoUrl },
  })
}

export function analysisEventsURL(id: string) {
  return `/api/analyze/jobs/${encodeURIComponent(id)}/events`
}
