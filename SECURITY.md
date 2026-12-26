# Security

## Reporting a problem

Please report it privately, not in an issue: on the
[Security tab](https://github.com/thomassbooth/floe/security/advisories/new) of the
repository, with "Report a vulnerability". Say which version of floe it is
(`floe version`), what someone could do with it, and how to reproduce it.

## Supported versions

Only the [latest release](https://github.com/thomassbooth/floe/releases/latest) gets
fixes.

## What floe can do

- Its server runs your programs as you, and listens only on a Unix socket in a
  directory that is private to you. It opens no network port.
- Whoever can connect to that socket can do all that you can, which includes every
  program that runs as you. A way for another user to connect is a vulnerability.
- Text from programs, agents and other machines is not trusted. A way for it to
  type into a window, answer an agent, or send escape sequences of its own to your
  terminal past what [the docs](docs/keys.md) say programs can do is one as well.
- floe reaches other machines only through your own `ssh`. It downloads something
  only when you agree to install floe on another machine, and checks that against
  the release's checksums.
