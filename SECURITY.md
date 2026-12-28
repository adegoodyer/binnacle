# Security policy

## Supported versions
- nothing is released yet; once it is, only the latest release gets security fixes

## Reporting a vulnerability
- report it privately through [GitHub security advisories](https://github.com/adegoodyer/binnacle/security/advisories/new), not as a public issue
- include the version (`binnacle version`), how you run it and steps to reproduce
- leave out your own hostnames, tokens and anything else about real systems - made-up names (`example.internal`) are fine
- expect a reply within 7 days

Problems in the design count too.

## In scope
- a config file, a markdown note or a pad that makes the page run script, load something from another origin or get round the Content Security Policy
- reading or writing a file outside the data directory, for example through a pad's name
- a status check sent anywhere the config doesn't name, or one that sends cookies or follows a redirect
- getting into the pads API (from v0.10) without a valid token, or a token that outlives its revocation
- tokens, search text, pad contents or client addresses reaching the logs, metrics or another user's browser
- anything that lets a request change the config or the notes - both are read-only to binnacle

## Out of scope
- binnacle having no login: it is meant to sit behind an authenticating proxy or a VPN, as the [README](README.md#security) says
- vulnerabilities in the services you link to, or in the proxy in front of binnacle: report those to whoever makes them
- what a config file you wrote yourself chooses to link to or check
