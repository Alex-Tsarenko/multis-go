export interface SessionTemplateParams {
  system_prompt: string
  messages: { role: string; content: string }[] | null
  temperature: number
  max_tokens: number
  tools: boolean
  tool_choice: string
  provider_options: Record<string, unknown> | null
}

export interface SessionTemplate {
  id: string
  name: string
  provider: string
  model: string
  enabled: boolean
  params: SessionTemplateParams
}

export interface ProviderInfo {
  id: string
  needs_key: boolean
}

export interface ModelInfo {
  id: string
  name?: string
  capabilities?: string[]
}

export interface ParamInfo {
  name: string
  supported: boolean
  description?: string
}

export interface ParamSet {
  params: ParamInfo[]
}

export interface ToolCall {
  id: string
  name: string
  arguments: string
}

export interface RunEvent {
  type: string
  content: string
  ts: string
}

export interface HistoryMessage {
  role: string
  content: string
  name?: string
  tool_call_id?: string
  reasoning?: string
  tool_calls?: ToolCall[]
  events?: RunEvent[]
  status?: string
}

export interface Session {
  id: string
  title?: string
  template_id: string
  workspace: string
  created_at: string
  messages?: HistoryMessage[]
}

export interface HelperModel {
  provider: string
  model: string
  temperature?: number | null
  max_tokens?: number | null
}

export interface Settings {
  workspace: string
  display_filters: {
    reasoning: boolean
    tool_calls: boolean
    tool_results: boolean
    confirmations: boolean
    model_text: boolean
    errors: boolean
  }
  max_run_steps: number
  helper_models: {
    decision: HelperModel
    text: HelperModel
  }
  helpers: {
    prompt_analyzer_enabled?: boolean | null
  }
  terminal_plugin?: string
}

export interface StreamEvent {
  type: string
  content?: string
  data?: unknown
  ts?: string
}

export interface TerminalEvent {
  type: 'out' | 'done' | 'confirm' | string
  content?: string
  code?: number
  reason?: string
}
