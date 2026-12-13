import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'

const root = resolve(process.argv[2])
const v2Build = resolve(root, 'packages/cli/script/build.ts')

function replaceRequired(file, marker, anchor, replacement) {
  const source = readFileSync(file, 'utf8').replace(/\r\n/g, '\n')
  if (source.includes(marker)) return
  if (source.split(anchor).length !== 2) throw new Error(`PrAImate runtime patch anchor changed in ${file}`)
  writeFileSync(file, source.replace(anchor, () => replacement))
}

if (existsSync(v2Build)) {
  replaceRequired(v2Build, "OPENCODE_CLI_NAME: \"'praimate-code'\"", "OPENCODE_CLI_NAME: \"'opencode'\"",
    "OPENCODE_CLI_NAME: \"'praimate-code'\"")
  // Shared runners can be rate-limited by the release API. The same pinned
  // release serves the archive and SHA-256 manifest at public download URLs.
  replaceRequired(v2Build, 'Promise<Map<string, string> | undefined>', 'Promise<Map<string, string>>',
    'Promise<Map<string, string> | undefined>')
  replaceRequired(v2Build, 'praimate:bun-release-download',
    '      if (!response.ok) throw new Error(`Failed to resolve Bun release ${release}: ${response.status}`)',
    '      if (response.status === 403 || response.status === 429) return undefined // praimate:bun-release-download\n' +
    '      if (!response.ok) throw new Error(`Failed to resolve Bun release ${release}: ${response.status}`)')
  replaceRequired(v2Build, 'const releaseURL = `https://github.com/oven-sh/bun/releases/download/',
    '  const url = assets.get(`${name}.zip`)\n' +
    '  if (!url) throw new Error(`Bun release ${release} does not include ${name}.zip`)\n' +
    '  const sumsUrl = assets.get("SHASUMS256.txt")\n' +
    '  if (!sumsUrl) throw new Error(`Bun release ${release} does not include SHASUMS256.txt`)\n' +
    '  const token = process.env.GH_TOKEN ?? process.env.GITHUB_TOKEN',
    '  const releaseURL = `https://github.com/oven-sh/bun/releases/download/${encodeURIComponent(release)}`\n' +
    '  const url = assets ? assets.get(`${name}.zip`) : `${releaseURL}/${name}.zip`\n' +
    '  if (!url) throw new Error(`Bun release ${release} does not include ${name}.zip`)\n' +
    '  const sumsUrl = assets ? assets.get("SHASUMS256.txt") : `${releaseURL}/SHASUMS256.txt`\n' +
    '  if (!sumsUrl) throw new Error(`Bun release ${release} does not include SHASUMS256.txt`)\n' +
    '  const token = assets ? process.env.GH_TOKEN ?? process.env.GITHUB_TOKEN : undefined')
  // Windows build hosts have Python, but may lack unzip on Bun's PATH.
  replaceRequired(v2Build, 'praimate:bun-archive', '  await $`unzip -oq ${archive} -d ${cache}`',
    '  if (process.platform === "win32") { // praimate:bun-archive\n' +
    '    const python = process.env.PRAIMATE_BUILD_PYTHON || "python3"\n' +
    '    await $`${python} -m zipfile -e ${archive} ${cache}`\n' +
    '  } else {\n' +
    '    await $`unzip -oq ${archive} -d ${cache}`\n' +
    '  }')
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
