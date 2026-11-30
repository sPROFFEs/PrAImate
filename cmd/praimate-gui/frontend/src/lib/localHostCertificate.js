const trustErrorPattern = /certificate signed by unknown authority|unable to get (?:local )?issuer certificate|unable to verify (?:the )?(?:first certificate|leaf signature)|self[ -]signed certificate|trusted host certificate changed|\b(?:UNABLE_TO_GET_ISSUER_CERT(?:_LOCALLY)?|UNABLE_TO_VERIFY_(?:LEAF_SIGNATURE|FIRST_CERTIFICATE)|DEPTH_ZERO_SELF_SIGNED_CERT|SELF_SIGNED_CERT_IN_CHAIN|CERT_UNTRUSTED|SEC_E_UNTRUSTED_ROOT)\b/i

function isTrustError(error) {
  for (let depth = 0; error && depth < 5; depth++, error = error.cause) {
    if (trustErrorPattern.test(String(error)) || trustErrorPattern.test(error.code || '')) return true
  }
  return false
}

export async function probeWithCertificateException({ endpoint, probe, inspect, trust, confirm, current = () => true }) {
  try { return { models: await probe(), trusted: false } }
  catch (error) {
    if (!isTrustError(error) || !current()) throw error
    const certificate = await inspect(endpoint)
    if (!current()) throw error
    const accepted = await confirm({
      title: 'Trust this host certificate?',
      message: `The certificate for ${certificate.origin} is not trusted by this system. Trust this certificate and its presented issuing CA chain?\nSHA-256: ${certificate.fingerprint}\nExpires: ${new Date(certificate.expires).toLocaleString()}${certificate.authorities?.length ? '\nIssuing CA SHA-256:\n' + certificate.authorities.join('\n') : ''}\nPrAImate pins this host certificate. OpenCode also receives the approved public certificates for its CLI process. Hostname and expiry checks remain enabled. If the issuer is unavailable or unknown, configure the server to send its intermediate chain or import a public CA in Host Settings.`,
      confirmLabel: 'Trust certificate',
      cancelLabel: 'Cancel'
    })
    if (!accepted || !current()) throw error
    await trust(endpoint, certificate.trust || certificate.pem)
    if (!current()) throw error
    return { models: await probe(), trusted: true }
  }
}
