import { route as ziggyRoute } from 'ziggy-js'

let cachedConfig

function ziggyConfig() {
  if (cachedConfig) {
    return cachedConfig
  }
  const el = document.getElementById('ziggy-routes-json')
  if (!el) {
    throw new Error('ziggy-routes-json is missing')
  }
  cachedConfig = JSON.parse(el.textContent)
  return cachedConfig
}

export function route(name, params, absolute = false) {
  return ziggyRoute(name, params, absolute, ziggyConfig())
}
