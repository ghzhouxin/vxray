export type TunStatusState = 'disabled' | 'transitioning' | 'enabled' | 'unknown'

export interface TunStatusResponse {
  enabled: boolean
  state: TunStatusState
}

export interface TunPreflight {
  ready: boolean
  xray_version: string
  sudo_ok: boolean
  issues: string[]
  setup_hint?: string
}
