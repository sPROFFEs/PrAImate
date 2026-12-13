export function voicePackages(items, modelId) {
  const model = items.find(item => item.kind === 'speech' && item.id === modelId)
  if (!model) return null
  const runtime = items.find(item => item.artifact_id === model.runtime_id)
  const missing = []
  if (!model.installed) missing.push(model.name)
  if (!runtime?.installed) missing.push(runtime?.name || 'whisper.cpp runtime')
  return { model, missing }
}
