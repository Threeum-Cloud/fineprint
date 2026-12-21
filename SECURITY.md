# Security policy

## Supported versions

Security fixes are released for the latest minor version.

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub: open the repository's **Security** tab and choose **Report a vulnerability**. Do not open a public issue.

Include what you found, how to reproduce it and the impact you expect. We aim to acknowledge reports within three working days and to agree a disclosure date with you. We credit reporters in the release notes unless you ask us not to.

## Scope

In scope: the `fineprint` binary and its install scripts, the release pipeline, the evidence-record format and anything that makes Fineprint leak data, change the machine without confirmation, or misreport a risk.

Out of scope: vulnerabilities in the runtimes Fineprint inspects (report those to their projects; Fineprint's job is to surface them).

## Verifying releases

Every release is signed with Sigstore and carries SLSA build provenance. See the README section on installing.
