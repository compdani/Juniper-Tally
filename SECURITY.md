# Juniper Tally Security Policy

## Reporting a vulnerability

Contact the Juniper Tally maintainer by private message. Mention Juniper Tally
and ask for a private channel for the details. Keep vulnerability details out
of public issues, pull requests, and comments.
[Maintainer contact on LinkedIn](https://www.linkedin.com/in/dani-urrutia)

In your private report, include:

- The affected version or commit, component, and deployment method.
- What happened, who could be affected, and the access needed to trigger it.
- Reproduction steps from an isolated test instance, using synthetic or
  redacted data.
- Any suggested fix or mitigation.

Remove credentials, personal information, and real financial records from
logs, screenshots, and other attachments.

## What to expect

The maintainer aims to acknowledge and triage reports promptly and coordinate
disclosure with the reporter. Please allow time to investigate and prepare a
fix. Include your preference for credit or anonymity.

## Scope and supported versions

The policy covers the Juniper Tally Go and Vue source and deployment files
in this repository. Check the current `main` branch if practical and give
the exact commit in your report. Security fixes target the current Juniper
Tally code.

Report upstream LineLedger findings to the upstream project. Report
vulnerabilities in PocketBase, other dependencies, or third-party services to
their respective maintainers.
[Upstream LineLedger security policy](https://github.com/lineledger/lineledger/security/policy)

Run tests on a local or isolated instance you control. Live deployments, other
users' data, denial-of-service testing, social engineering, and physical attacks
are outside this policy's scope.

## Safe harbor

The Juniper Tally maintainer considers good-faith security research that
follows this policy authorized within the scope above and will not pursue or
support legal action for that research. Use only accounts and test instances
you own or have explicit permission to access. Avoid accessing or modifying
anyone else's data, disrupting service, or going beyond what is needed to
confirm the issue. Give the maintainer a reasonable opportunity to address
the issue before public disclosure. If the scope is unclear, ask privately
before testing.
