# PrAImate 1.3.11

[Install Desktop, Server or Android](https://github.com/sPROFFEs/PrAImate/blob/v1.3.11/docs/INSTALLATION.md).

- Local LLM HTTPS connections can recover a missing intermediate certificate via
  the issuer URL when the completed chain leads to a trusted root. Hostname and
  expiry checks still apply. Downloaded certificates cannot become trust anchors.
- PrAImate CLI, model discovery, and managed OpenCode and PrAImate Code sessions
  share the same TLS verification. Existing host exceptions and imported CAs
  continue to work.
- Host Settings offers the existing confirmation for issuer errors from CLI
  runtimes. If an endpoint does not provide a usable issuer URL or its root is
  unknown, configure the server's full chain or import a public CA for that host.

Desktop and Server packages include **Linux ARM64/aarch64**. Shared standalone
tools appear once per platform. The signed Android preview is **1.3.11**.
`SHA256SUMS` covers the release artifacts, including the Windows compatibility
aliases.
