# PrAImate 1.3.16

[Install Desktop, Server or Android](https://github.com/sPROFFEs/PrAImate/blob/v1.3.16/docs/INSTALLATION.md).

- OpenClaude uses the certificate trust saved in Local LLM for managed HTTPS providers. Certificate errors point to the host settings without retrying a failed verification.
- OpenCode and PrAImate Code pick up current credentials when launching a registered local model. Studio passes the selected provider credentials to its native terminal. Windows launches support npm command shims.
- PrAImate CLI preserves task evidence through context compaction and resumes, and stops repeating tool calls that produce no new results.
- The interactive CLI renders streamed Markdown, shows recent session history and includes a `doctor` command for model and endpoint diagnostics.

Desktop and Server archives include Linux ARM64/aarch64. The signed Android preview is **1.3.16**. `SHA256SUMS` covers the main release artifacts. Independently versioned tool releases carry their own checksums.
