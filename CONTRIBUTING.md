# Contributing

Thanks for helping. Bug reports, ideas and pull requests are welcome.

## Before you start

- Vicent is early: there is a plan ([docs/plan.md](docs/plan.md)) and not much code yet. For
  anything bigger than a small fix, open an issue first so we can agree on the approach.
- Security problems go privately through GitHub (**Security → Report a vulnerability** on
  this repository), not public issues.

## Building and checking

There is no build yet. Once there is, this section lists the commands to run before opening
a pull request, and pull requests will need tests for new behaviour.

A few rules the code will rely on, from the plan: original media is never overwritten (every
edit makes a new version or is non-destructive, and can be undone); Vicent only reads and
writes in folders the user allowed; API keys and tokens live in the encrypted local vault
and never appear in logs, arguments or commits; Claude is only reached through the user's
official CLI; and every dependency must be compatible with the AGPL-3.0.

## Texts

Write code, UI texts, docs and commit messages in English.

## Contributor License Agreement

Before we can merge your first pull request, you need to agree to the
[Contributor License Agreement](CLA.md). To do that, add this comment to your pull request:

> I have read the CLA Document and I hereby sign the CLA

A bot asks for it on your first pull request and records your signature, so you only sign
once.

You keep the copyright in your contribution. The agreement lets the project also offer
Vicent under other licenses (for example in a hosted service), which an AGPL-only
contribution would not allow.
