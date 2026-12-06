# Third-party source snapshots

PrAImate preserves licensed upstream source under independent vendor refs.
Build scripts resolve an exact commit from the manifest under
`internal/installer/manifests/`. The rebranding and runtime/TLS patches for
OpenCode remain in PrAImate's application branches.

| Tool | Pinned vendor ref | Upstream source |
| --- | --- | --- |
| PrAImate Code | `vendor/praimate-code/v2.4.5` | OpenCode 2.4.5 |
| Graphify | `vendor/graphify/v0.9.127` | Graphify 0.9.127 |
| REA | `vendor/rea/v7.0.0` | REA 7.0.0 source without optional Git submodules |
| Scrapling | `vendor/scrapling/v0.5.2` | Scrapling 0.5.2 source |
| gstack | `vendor/gstack/v1.109.0.0` | gstack 1.109.0.0 source |

The bootstrap OpenCode and Graphify trees in this directory are retained for
release and recovery builds while vendor refs are prepared for publication.
Builds use the pinned vendor tag when available locally. With
`PRAIMATE_REQUIRE_VENDOR=1`, they require and verify the tag. A bootstrap tree
can be used only when its Git tree ID matches the manifest.

See [Managed tools](../docs/MANAGED-TOOLS.md) for verified distribution,
offline installation, license handling and the independent upgrade procedure.
