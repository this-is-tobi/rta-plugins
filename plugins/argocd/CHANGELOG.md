# Changelog

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/argocd/v0.1.2...plugins/argocd/v0.2.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.1.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/argocd/v0.1.1...plugins/argocd/v0.1.2) (2026-12-30)


### Bug Fixes

* **argocd:** a Secret written as YAML with a tag or an anchor is hidden in a diff ([a96cee0](https://github.com/this-is-tobi/rta-plugins/commit/a96cee015f0871302e7fec859ed7daf00e041307))
* **argocd:** an agent is not given the value of a manifest that was refused ([68008ef](https://github.com/this-is-tobi/rta-plugins/commit/68008efd1ff6de0a64eeed0eac0c2b29aabf1e78))


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.1.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/argocd/v0.1.0...plugins/argocd/v0.1.1) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## 0.1.0 (2026-12-30)


### Features

* **argocd:** compare with git again, and deploy what git says, behind a grant ([322c580](https://github.com/this-is-tobi/rta-plugins/commit/322c58006d7e408c6f05d228fe80d65feb534e1d))
* **argocd:** read what argo cd has out of sync or unhealthy, and why ([8fa0763](https://github.com/this-is-tobi/rta-plugins/commit/8fa0763a5a458f678c9d7c1138b2f2992c8601ee))
* **argocd:** show what a sync would change, behind a grant ([84149c6](https://github.com/this-is-tobi/rta-plugins/commit/84149c65a215dd43f3e8be8fceb0dddb0ed4203a))


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))
