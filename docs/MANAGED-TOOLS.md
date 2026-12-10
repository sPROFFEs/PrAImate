# Managed tools and release packages

PrAImate stores source snapshots and installable packages separately. A tool
manifest under `internal/installer/manifests/` pins the vendor commit and the
size and SHA-256 of every package the application can install. The application
embeds those pins. A checksum downloaded alongside an asset is useful when
publishing or reviewing it. The installer uses its compiled-in checksum.

## Supported versions

| Tool | Source | Runtime | Package availability |
| --- | --- | --- | --- |
| PrAImate Code | OpenCode 2.4.5 | Bun 1.4.4 standalone | Linux amd64 standard and baseline packages. |
| Graphify | Graphify 0.9.127 | PyInstaller standalone | Linux amd64 package. |
| REA | REA 7.0.0 | Node 24.22.1 included | Linux amd64 package. An existing npm installation remains usable. |
| Scrapling | Scrapling 0.5.2 | Python 3.12.12, locked wheels and Chromium included | Linux amd64 package. Chromium still needs the host's Linux shared libraries. |
| gstack | gstack 1.109.0.0 | Bash and Bun | Portable source package. Setup installs dependencies and registers skills for supported hosts. |

The managed package manifests specify independent releases. Local import works
before publication. The app release workflow continues to build and bundle
PrAImate Code and Graphify on its native platforms. A separate verified asset
pin enables independent downloads for each additional platform.

PrAImate Code keeps each default launch in a private runtime so its provider,
TLS and MCP settings reach OpenCode 2.x. Existing OpenCode MCP configurations
continue to expose their tools directly. OpenCode 2.x retry events and usage
reports feed the existing PrAImate activity and usage views.
PrAImate passes Local LLM token limits to PrAImate Code and OpenCode for direct
and registered local routes. When available, serving metadata caps the model's
context window. The default output reserve is at most 4,096 tokens. Set an
explicit output limit in Local LLM for a model that needs a larger reserve.
Code and Studio launch an interactive terminal through `mini` when OpenCode
2.x accepts the selected model only there. Sessions opened without a model
use the full terminal interface. Headless chat and Workers keep using `run`.
The x64 standalone assets use Bun 1.4's baseline instruction set. The
`-baseline` filename remains available for existing installers.

OpenClaude sessions launched by PrAImate use Local LLM certificate trust for
selected HTTPS routes and registered Local LLM profiles. If verification fails,
check the host's certificate in Local LLM settings.

## Install, repair and roll back

For OpenCode and PrAImate Code, a saved Local LLM key is resolved when a
managed session launches. Previously registered providers pick up newly added
keys on their next launch. Code and Chat support the Windows npm shim and the
native executable. The VS Code Studio terminal receives the selected provider's
credentials through its authenticated launch plan. Restart a running native
terminal after changing its key. A terminal opened independently uses the
environment and provider configuration of that terminal.

On **CLI & Tools**, select **Install…** or **Update / reinstall…** to download
the package. If you already downloaded the matching release asset, select
**Package options → Install from file…**. PrAImate checks the file against the
same size and SHA-256 used for downloads. Existing Graphify and REA
installations continue to resolve until a managed package is installed.

With a PrAImate build that includes the managed package manifests:

```sh
praimate --install-tool scrapling
praimate --install-tool rea --from-file /path/to/praimate-rea-7.0.0-linux-amd64.tar.gz --offline
praimate --install-tool scrapling --offline
praimate --rollback-tool scrapling
```

The installer checks a compatible bundled package, the verified local cache,
then the exact release asset. Use `--from-file` for direct import. Import
verifies the file into a private cache, so `--offline` can reuse it later. If
configured, `PRAIMATE_MANAGED_TOOL_MIRROR` supplies an HTTPS base URL for the
same `<release-tag>/<asset>` path. Mirrored assets match the same compiled-in
size and hash. An unavailable package produces an error with the requested
tool, version or release asset.

The installer verifies and extracts into a new directory, checks the runtime
and checks stdio for managed MCP tools before activating the generation.
Scrapling creates its virtual environment at its final path and installs
from the included wheelhouse. Failed or cancelled checks leave the active
installation in place. Reinstalling repairs the active tool with a new copy.
**Rollback** selects the previous saved package. Existing processes retain
their executable paths and can finish before you reopen them. Retained
generations and cache files use disk space.

Graphify and REA also expose an explicit **upstream fallback** installation
method for their fixed versions, where the corresponding runtime is available.
Use `--upstream` to opt in on the command line.

## gstack skills

Install from **CLI & Tools** or run `praimate --install-tool gstack`. The
verified source comes from the `vendor/gstack` snapshot. Setup uses Bash and
Bun to install dependencies and links skills into supported detected hosts.
Reopen those sessions after installation. The setup path needs network
access even when you use a local archive. Chromium is provisioned by gstack
when a browser skill first needs it. Use PrAImate to update or restore the
installed package.

## Scrapling MCP

Install or import the package with an unlocked profile. PrAImate checks the
stdio connection and registers **Scrapling (local web browser)** as
`praimate-scrapling`. Find it under **MCP** and select it for a chat, agent or
other compatible session. Reopen live terminals to apply an updated launch
configuration. **Test connection** shows the currently advertised tools.

Select the **Scrapling profile** when editing the server in **MCP**. PrAImate stores this as `PRAIMATE_SCRAPLING_PROFILE`:

| Profile | Available operations |
| --- | --- |
| `reader` (default) | `make_request` for GET and `browser_fetch_once` for a single rendered page, with Markdown or text extraction. |
| `browser` | Adds isolated browser sessions, navigation, extraction, snapshots, bounded screenshots, scrolling and explicit closure. |
| `advanced` | Adds page resource types and response sizes to the Browser profile. |

The adapter uses the SDK's stdio tool registry for both discovery and
invocation. The browser only loads allowed GET resources through the same
destination checks as the HTTP reader. Requests use the resolved and validated
IP, normal TLS validation and bounded reads. It excludes proxy settings,
credentials, filesystem URLs, page-supplied commands, state persistence and
arbitrary JavaScript tool arguments. Browser sessions expire and their state
stays within the MCP process. Use **Close session** when finished.

A server administrator can explicitly list private development origins in
`PRAIMATE_SCRAPLING_PRIVATE_ORIGINS`, separated by commas. Include the scheme
and port, for example `http://127.0.0.1:8080`. Destinations are matched by exact
origin, including after HTTP redirects. Directory paths and wildcard origins
are excluded. For managed agent runs, allow both Network and External Services
and use the usual approval policy. On text-only PrAImate turns use
`browser_observe` or `browser_extract` in place of a screenshot.

Import the [Web Researcher sample](../samples/agents/web-researcher.yaml) from
**Agents** if you want a ready-made persona for reviewing documentation.
Its research workflow records URLs and uses bounded extracts. Puppeteer and
existing custom MCP settings are still available.

## Maintain a tool independently

Vendor branches keep upstream licenses, lockfiles and provenance. PrAImate
scripts and patches live on the application branches. Bootstrap snapshots for
OpenCode and Graphify match the exact previously shipped trees. The REA snapshot
excludes Git submodules. Its package uses the npm publication with its pinned
integrity, verifies the launcher and license against the source, and records
the installed npm dependency inventory. Scrapling verifies Python source
against the pinned wheel and carries the locked wheelhouse and license inventory.

```sh
scripts/vendor-tool.sh export scrapling /tmp/review-scrapling
python3 scripts/verify-managed-tools.py scrapling --require-ref
```

Run `scripts/update-scrapling.sh VERSION` with the explicit upstream version to prepare a
local vendor commit and a versioned ref. Review the diff and compatibility
before updating the PrAImate manifest and dependency locks. Rebuild only the
tool being updated. For gstack, use `scripts/update-vendor-tool.sh gstack VERSION`
with the upstream four-part stable version. OpenCode and Graphify builders accept
`PRAIMATE_REQUIRE_VENDOR=1` to enforce the vendor ref during validation. Their
bootstrap trees remain available for recovery until the snapshots are published
and the migrated builds are verified.

The **Managed tool packages** workflow builds the selected source pin on Linux
amd64 with read-only repository access. Promote a tested asset by reviewing the
generated pin and embedding it in the application manifest. A dispatch with
the artifact run ID verifies the pin again and prepares the independent tool
release. Publish the exact assets for every pinned platform before releasing
a PrAImate version that advertises their normal download. The application
release workflow checks each published package's name, size and checksum
metadata.

Publish the vendor refs before triggering the package builds.

```sh
git push --atomic origin vendor/praimate-code vendor/graphify vendor/rea vendor/scrapling vendor/gstack \
  refs/tags/vendor/praimate-code/v2.4.5 refs/tags/vendor/graphify/v0.9.127 \
  refs/tags/vendor/rea/v7.0.0 refs/tags/vendor/scrapling/v0.5.2 refs/tags/vendor/gstack/v1.109.0.0
```

Verify the files generated under `dist/managed-tools` before a manual upload:

```sh
python3 scripts/verify-managed-tools.py rea --require-ref --assets dist/managed-tools
python3 scripts/verify-managed-tools.py scrapling --require-ref --assets dist/managed-tools
python3 scripts/verify-managed-tools.py graphify --require-ref --assets dist/managed-tools
python3 scripts/verify-managed-tools.py praimate-code --require-ref --assets dist/managed-tools
python3 scripts/verify-managed-tools.py praimate-code --assets dist/managed-tools --platform linux-amd64-baseline
python3 scripts/verify-managed-tools.py gstack --require-ref --assets dist/managed-tools
```

GitHub is the normal distribution host. The runnable packages already on disk
or in the verified cache can install with the network disconnected. Rebuilding
needs the locked Bun or Python dependencies, Node distribution, npm artifact
and Chromium build inputs as applicable. REA capabilities that call optional
external analyzers still need those tools locally. Scrapling needs network
access to the approved sites when asked to read or render them.

License notices accompany the packages. REA, OpenCode and Graphify retain
their historical MIT notices. Graphify 0.9.127 also includes its Apache-2.0
license and upstream notice. Scrapling retains its BSD-3-Clause notice and its
Python runtime retains the PSF notices. The Node and Chromium distributions include
their own third-party notices. Review those and the dependency inventories
when changing a pin or publishing a platform build.
