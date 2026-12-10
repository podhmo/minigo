import { route as ziggyRoute } from 'ziggy-js'
import generatedConfig from '../generated/ziggy-routes.json'

let cachedConfig

function ziggyConfig() {
  if (!cachedConfig) {
    cachedConfig = { ...generatedConfig, url: window.location.origin }
  }
  return cachedConfig
}

export function route(name, params, absolute = false) {
  return ziggyRoute(name, params, absolute, ziggyConfig())
}
