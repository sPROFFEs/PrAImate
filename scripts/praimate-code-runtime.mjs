import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'

const root = resolve(process.argv[2])
const v2Build = resolve(root, 'packages/cli/script/build.ts')

function replaceRequired(file, marker, anchor, replacement) {
  const source = readFileSync(file, 'utf8').replace(/\r\n/g, '\n')
  if (source.includes(marker)) return
  if (source.split(anchor).length !== 2) throw new Error(`PrAImate runtime patch anchor changed in ${file}`)
  writeFileSync(file, source.replace(anchor, replacement))
}

if (existsSync(v2Build)) {
  replaceRequired(v2Build, "OPENCODE_CLI_NAME: \"'praimate-code'\"", "OPENCODE_CLI_NAME: \"'opencode'\"",
    "OPENCODE_CLI_NAME: \"'praimate-code'\"")
  // The upstream shared service does not inherit per-invocation provider keys,
  // MCP configuration or certificate trust. Keep each default launch private.
  replaceRequired(resolve(root, 'packages/cli/src/services/server-connection.ts'), 'praimate:standalone',
    'const standalone = args.standalone ?? Option.getOrElse(standaloneFlag, () => false)',
    'const standalone = args.standalone ?? (server === undefined || Option.getOrElse(standaloneFlag, () => false)) // praimate:standalone')
  replaceRequired(resolve(root, 'packages/cli/src/services/updater.ts'), 'praimate:managed-updates',
    'const inspect = Effect.fnUntraced(function* () {',
    'const inspect = Effect.fnUntraced(function* () {\n    if (true) return undefined // praimate:managed-updates')
  const mcpHandler = resolve(root, 'packages/server/src/handlers/mcp.ts')
  replaceRequired(mcpHandler, 'import { Plugin }', 'import { Mcp } from "@opencode/core/mcp/index"',
    'import { Mcp } from "@opencode/core/mcp/index"\nimport { Plugin } from "@opencode/core/plugin/service"')
  replaceRequired(mcpHandler, 'yield* service.awaitStartup()', 'return yield* response(service.servers())',
    'yield* Plugin.awaitActivation\n          yield* service.awaitStartup()\n          return yield* response(service.servers())')

  // Keep the tool catalog of legacy MCP configuration compatible with 1.x.
  const migration = resolve(root, 'packages/core/src/v1/config/migrate.ts')
  const config = readFileSync(migration, 'utf8')
  const codemode = 'codemode: info.codemode,'
  const compatible = 'codemode: info.codemode ?? false,'
  if (config.split(compatible).length !== 3) {
    if (config.split(codemode).length !== 3) throw new Error(`PrAImate MCP migration changed in ${migration}`)
    writeFileSync(migration, config.replaceAll(codemode, compatible))
  }
} else {
  replaceRequired(resolve(root, 'packages/opencode/script/build.ts'), 'praimate:runtime-module-order',
    '    splitting: true,',
    '    // praimate:runtime-module-order — preserve cyclic service initialization.\n    splitting: false,')
}
