process.env.REA_MCP_TOOL_FAMILIES = 'artifact,managed,firmware,uefi,android,pcap,flutter'
process.env.REA_MCP_TOOL_CATALOG_PROFILE = 'full'
process.argv = [process.execPath, process.argv[1], 'mcp']
await import('./node_modules/rea-agents/scripts/rea.mjs')
