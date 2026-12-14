# Reporting a security issue

Spore is an offline prototype. Include the commit you tested so a maintainer can reproduce the problem. There are no supported production releases yet.

Keep suspected vulnerabilities out of public issues, discussions, and pull requests. This includes cases where a job could read another project's files, expose credentials, or remove storage it doesn't own.

1. Open [Spore's Security tab](https://github.com/flwrenn/spore/security). If **Report a vulnerability** is available, use it to contact the maintainer privately.
2. If the option is missing, [request a private contact](https://github.com/flwrenn/spore/issues/new). If GitHub shows a template chooser, select **Blank issue**. Use **Private security contact requested** as the entire title and leave the body empty. The request is public. Wait for a private channel before sharing any details.
3. In the private report, describe the impact, the affected version or commit, and the smallest steps that reproduce the problem. Use fictional names and test data. Omit real tokens, addresses, private logs, and workspaces.

If a credential was exposed, revoke or rotate it promptly. Removing it from a post or commit leaves existing copies usable.
