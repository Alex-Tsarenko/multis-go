export interface AgentProfileParams {
  system_prompt: string
  messages: { role: string; content: string }[] | null
  temperature: number
  max_tokens: number
  tools: boolean
  tool_choice: string
  provider_options: Record<string, unknown> | null
}

export interface AgentProfile {
  id: string
  name: string
  provider: string
  model: string
  enabled: boolean
  params: AgentProfileParams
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

export interface AgentEvent {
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
  events?: AgentEvent[]
  status?: string
}

export interface Session {
  id: string
  profile_id: string
  workspace: string
  created_at: string
  messages?: HistoryMessage[]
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
  max_agent_steps: number
  helper_agents: {
    prompt_analyzer: string
    prompt_analyzer_enabled?: boolean | null
    command_checker: string
  }
}

export interface AgentStreamEvent {
  type: string
  content?: string
  data?: unknown
  ts?: string
}
