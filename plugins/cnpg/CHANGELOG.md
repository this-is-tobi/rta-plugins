# Changelog

## [0.24.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.23.2...plugins/cnpg/v0.24.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.23.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.23.1...plugins/cnpg/v0.23.2) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.23.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.23.0...plugins/cnpg/v0.23.1) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.23.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.22.4...plugins/cnpg/v0.23.0) (2026-12-30)


### Features

* **cnpg:** the clusters have an overview for the dashboard ([b397bae](https://github.com/this-is-tobi/rta-plugins/commit/b397baee6c437f341b13503b30c40009bc03613c))


### Bug Fixes

* **cnpg:** backups taken through the barman-cloud plugin are judged by its record ([a45da59](https://github.com/this-is-tobi/rta-plugins/commit/a45da59645939ebfb1ab846481eb2a4ab3b03952))
* **cnpg:** the name of an ObjectStore is never read by kubectl as a flag ([db7959d](https://github.com/this-is-tobi/rta-plugins/commit/db7959d9f9afb27592db968d04fc3443210fcb67))
* **kube,cnpg,docker,terraform:** a program left running does not hold the answer ([ce207e6](https://github.com/this-is-tobi/rta-plugins/commit/ce207e63c6fa031beedae50835440b8334b26c87))


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.22.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.22.3...plugins/cnpg/v0.22.4) (2026-12-29)


### Bug Fixes

* **cnpg:** a backup is asked of the cluster that was looked at ([82315ee](https://github.com/this-is-tobi/rta-plugins/commit/82315eefb3dd2ddc2962aed7a909ac4230e36530))
* **cnpg:** a cell with nothing in it is empty ([caa7122](https://github.com/this-is-tobi/rta-plugins/commit/caa712221f1c377dcd5c5b3605c670a1e2624efd))


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.22.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.22.2...plugins/cnpg/v0.22.3) (2026-12-29)


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.22.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.22.1...plugins/cnpg/v0.22.2) (2026-12-28)


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.22.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.22.0...plugins/cnpg/v0.22.1) (2026-12-27)


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.22.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.21.2...plugins/cnpg/v0.22.0) (2026-12-26)


### Features

* **cnpg:** a cluster being set up and a backup being taken are under way ([1c67d2d](https://github.com/this-is-tobi/rta-plugins/commit/1c67d2dd0d474f2ad6b4dfd24369df61b7a72f7c))

## [0.21.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.21.1...plugins/cnpg/v0.21.2) (2026-12-26)


### Bug Fixes

* **cnpg:** no call leaves past a proxy variable that does not read ([7362f46](https://github.com/this-is-tobi/rta-plugins/commit/7362f46d927f86ebddc0ba2ef3247d805f1bde1c))


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.21.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.21.0...plugins/cnpg/v0.21.1) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.21.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.20.1...plugins/cnpg/v0.21.0) (2026-12-25)


### Features

* **cnpg:** a backup is asked for from the row of another one ([a2e8d31](https://github.com/this-is-tobi/rta-plugins/commit/a2e8d31d6a6379afe05c6dc6d7ed7c6b5a6fc01f))


### Bug Fixes

* **cnpg:** a backup list at its most no longer says to raise the limit ([e97fa8c](https://github.com/this-is-tobi/rta-plugins/commit/e97fa8c47933be1619c38b5300e3b2079db8e4cd))
* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.20.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.20.0...plugins/cnpg/v0.20.1) (2026-12-24)


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.20.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.19.0...plugins/cnpg/v0.20.0) (2026-12-24)


### Features

* **cnpg:** a tile with no cluster to ask says what fills it in ([c7dab44](https://github.com/this-is-tobi/rta-plugins/commit/c7dab4429c35d9dde98882e7e6173616eaa16405))
* **cnpg:** back up the cluster of a row, or of the page ([6a68fd8](https://github.com/this-is-tobi/rta-plugins/commit/6a68fd8e278bbcc95a6c42ce167ed1ed6aeedac4))


### Bug Fixes

* **cnpg:** a cluster that does not answer is told in kubectl's sentence, not in a line of its log ([686505d](https://github.com/this-is-tobi/rta-plugins/commit/686505d6e8ca75ab447d03630c73c005d8287619))
* **cnpg:** a kubeconfig with no current context is no longer a cluster that did not answer ([c4ce136](https://github.com/this-is-tobi/rta-plugins/commit/c4ce1361799f50bcd691f57ca4df53cbe4376093))
* **cnpg:** enter on a cluster that was not found no longer opens one of another namespace ([7f5fa21](https://github.com/this-is-tobi/rta-plugins/commit/7f5fa216e7befce63028c8f4607ad9a98ecbf039))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.19.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.18.2...plugins/cnpg/v0.19.0) (2026-12-23)


### Features

* **cnpg:** the list says which finding, and enter on a row opens its cluster ([b9d379a](https://github.com/this-is-tobi/rta-plugins/commit/b9d379ab98451a1ab8a0b08a108536de24d53de8))
* **cnpg:** the page of a cluster opens with what is wrong with it ([e0b0262](https://github.com/this-is-tobi/rta-plugins/commit/e0b02620a34cbb0b1c38201164336e86dde8b6c7))


### Bug Fixes

* **cnpg:** a certificate the operator renews warns once its renewal is overdue ([d08647a](https://github.com/this-is-tobi/rta-plugins/commit/d08647a34c4512f5788fc5a5badee5e02b28cf93))
* **cnpg:** a cluster is not a warning for as long as its backup runs ([e509c0d](https://github.com/this-is-tobi/rta-plugins/commit/e509c0dbe985e3cb0cfbfe0c56b795d36e1f0160))
* **cnpg:** a cluster that is being created is not one without a primary ([37ce9b2](https://github.com/this-is-tobi/rta-plugins/commit/37ce9b236a1099b343a20d39bfc7a17b20d09600))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.18.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.18.1...plugins/cnpg/v0.18.2) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.18.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.18.0...plugins/cnpg/v0.18.1) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.18.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.17.1...plugins/cnpg/v0.18.0) (2026-12-22)


### Features

* **cnpg:** name a backup and a volume by their own name in a wide read ([178688d](https://github.com/this-is-tobi/rta-plugins/commit/178688df45e88f5fa900844b8f89c71fa7e6dec5))


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.17.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.17.0...plugins/cnpg/v0.17.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.16.5...plugins/cnpg/v0.17.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.16.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.16.4...plugins/cnpg/v0.16.5) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.16.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.16.3...plugins/cnpg/v0.16.4) (2026-12-20)


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.16.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.16.2...plugins/cnpg/v0.16.3) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.16.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.16.1...plugins/cnpg/v0.16.2) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.16.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.16.0...plugins/cnpg/v0.16.1) (2026-12-18)


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.15.7...plugins/cnpg/v0.16.0) (2026-12-15)


### Features

* **cnpg:** the declaration names kubectl, the program every call runs ([5858158](https://github.com/this-is-tobi/rta-plugins/commit/58581589b8bdd5c3a0530aa23b5cf8aa2c451797))


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.15.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.15.6...plugins/cnpg/v0.15.7) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.15.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.15.5...plugins/cnpg/v0.15.6) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.15.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.15.4...plugins/cnpg/v0.15.5) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.15.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.15.3...plugins/cnpg/v0.15.4) (2026-11-28)


### Dependencies

* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.15.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.15.2...plugins/cnpg/v0.15.3) (2026-11-16)


### Dependencies

* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.15.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.15.1...plugins/cnpg/v0.15.2) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.15.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.15.0...plugins/cnpg/v0.15.1) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.14.5...plugins/cnpg/v0.15.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* **cnpg:** plugins.cnpg.backup.method, backup.target and backup.online are backup.request.method, backup.request.target and backup.request.online.

### Features

* **cnpg:** a backup request's settings are keys of its own, on rta v0.60.0 ([21afe06](https://github.com/this-is-tobi/rta-plugins/commit/21afe064a906fe8f370998c7cf94610ab5f7b692))


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))

## [0.14.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.14.4...plugins/cnpg/v0.14.5) (2026-11-07)


### Dependencies

* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.14.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.14.3...plugins/cnpg/v0.14.4) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.14.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.14.2...plugins/cnpg/v0.14.3) (2026-11-02)


### Dependencies

* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.14.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.14.1...plugins/cnpg/v0.14.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.14.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.14.0...plugins/cnpg/v0.14.1) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.13.2...plugins/cnpg/v0.14.0) (2026-11-01)


### Features

* **cnpg:** a backup's durations and times carry their values ([f90ba92](https://github.com/this-is-tobi/rta-plugins/commit/f90ba92d764599715156b581a602e54ab1a7a60e))


### Bug Fixes

* **cnpg:** a volume's sizes are compared and shown in bytes ([6183d9b](https://github.com/this-is-tobi/rta-plugins/commit/6183d9b66a463a194e9dcb1d1c366d70a0f704ed))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.13.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.13.1...plugins/cnpg/v0.13.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.13.0...plugins/cnpg/v0.13.1) (2026-10-31)


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.12.2...plugins/cnpg/v0.13.0) (2026-10-26)


### Features

* **cnpg:** a refusal of one input names it ([dd0cc84](https://github.com/this-is-tobi/rta-plugins/commit/dd0cc847f2cba1487cf3e067e4e4a3bec6820d64))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.12.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.12.1...plugins/cnpg/v0.12.2) (2026-10-26)


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.12.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.12.0...plugins/cnpg/v0.12.1) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.11.0...plugins/cnpg/v0.12.0) (2026-10-19)


### Features

* **cnpg:** complete the namespaces and clusters of a list as they are typed ([11c080c](https://github.com/this-is-tobi/rta-plugins/commit/11c080c4679c31782265dee4be065dd4fcb6f1d3))


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.10.0...plugins/cnpg/v0.11.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **cnpg:** a script or an agent that matches the code of a cnpg failure changes `cnpg.forbidden` to `cnpg.denied` and `cnpg.unauthenticated` to `cnpg.auth.failed`, and matches `cnpg.login` as well where it meant a credential plugin that failed: that one was `cnpg.unauthenticated` and is no longer. A listing over several namespaces one of which answered 401 is an error coded `cnpg.auth.failed` and no longer a page with a warning. The messages and hints of the other failures are unchanged. No README changes, since no declaration names any of these codes. rta's own documentation of the codes a tile keeps refreshing names `cnpg.unauthenticated` still, and changes in rta with the release that carries this.

### Bug Fixes

* **cnpg:** name a refused credential cnpg.auth.failed or cnpg.denied ([008fdf1](https://github.com/this-is-tobi/rta-plugins/commit/008fdf1f58e199b5db068cdad21d0eeb41bb28d6))


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.9.0...plugins/cnpg/v0.10.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **cnpg:** `namespace` and `cluster` of cnpg.list, cnpg.backup.list and cnpg.storage are arrays over MCP. An agent that sent a string should send ["name"]; a bare string is still read as one name by the host, but a client that validates against the published schema will reject it. The command line is compatible (`--namespace x` works, and repeats or takes commas). A name with surrounding blanks, which these reads used to trim, is refused as cnpg.name.invalid. The live completion of the cluster and namespace names on those inputs is gone, since the host offers it on text inputs only; under a fence the host completes the fenced names. A list written under `plugins.cnpg.namespace` or `plugins.cnpg.cluster` in the config, or in a profile's `set:`, is read by these three reads and refused (core.input.type) by cnpg.status, cnpg.backup.show and cnpg.backup.request, which declare the same keys as text, and `rta config check` reports nothing wrong with it: write a list in the tile's `with:`, in the call or in a profile's `only:` fence, and a single name in the config.

### Bug Fixes

* **cnpg:** the listings read a list of namespaces and clusters, one call per namespace ([b5f36e0](https://github.com/this-is-tobi/rta-plugins/commit/b5f36e0d3f618f4658d56c234c23b886b4368bb7))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.8.0...plugins/cnpg/v0.9.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **cnpg:** grade each cluster by its worst finding and show its backup in the list

### Features

* **cnpg:** grade each cluster by its worst finding and show its backup in the list ([49a4f52](https://github.com/this-is-tobi/rta-plugins/commit/49a4f52655b43e0353487605f64e68ec37210c1b))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.7.0...plugins/cnpg/v0.8.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **cnpg:** give a hung cluster and a refusal the codes kube gives them

### Bug Fixes

* **cnpg:** give a hung cluster and a refusal the codes kube gives them ([91dd250](https://github.com/this-is-tobi/rta-plugins/commit/91dd2500d0626450c15486a799598694beb37b4a))


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.6.5...plugins/cnpg/v0.7.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **cnpg:** an empty cluster, backup or volume listing is its table

### Bug Fixes

* **cnpg:** an empty cluster, backup or volume listing is its table ([d2054e8](https://github.com/this-is-tobi/rta-plugins/commit/d2054e865e0494c3942f3474bbb0fb7ce3cdd6ff))
* **cnpg:** point the lag hint at pg.replication.status ([27fd98e](https://github.com/this-is-tobi/rta-plugins/commit/27fd98e3e346fcf2daae1e501f762a1776231189))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.6.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.6.4...plugins/cnpg/v0.6.5) (2026-10-17)


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.6.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.6.3...plugins/cnpg/v0.6.4) (2026-10-16)


### Bug Fixes

* **cnpg:** a list under a cluster fence lists that cluster and no other ([23f8e83](https://github.com/this-is-tobi/rta-plugins/commit/23f8e83ae9fde7ca26899e207b5a935fe989102b))


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.6.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.6.2...plugins/cnpg/v0.6.3) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.6.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.6.1...plugins/cnpg/v0.6.2) (2026-10-16)


### Bug Fixes

* **cnpg:** a failure an older backup arrangement left is not a warning on a plugin cluster ([c054a00](https://github.com/this-is-tobi/rta-plugins/commit/c054a003878b8824379dd8d5b1440784c75dc003))

## [0.6.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.6.0...plugins/cnpg/v0.6.1) (2026-10-15)


### Bug Fixes

* **cnpg:** the namespace is declared before the switch that widens it ([7aa13df](https://github.com/this-is-tobi/rta-plugins/commit/7aa13df7c34b66f86dd90a87835a32deec8250c3))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.5.0...plugins/cnpg/v0.6.0) (2026-10-14)


### Features

* **cnpg:** show the wal range a backup records ([4a0a11e](https://github.com/this-is-tobi/rta-plugins/commit/4a0a11ec3ac6d010bbadc5ba261ec8ff4cd969a9))
* **cnpg:** status says where every standby's lsn is read, and as whom ([549dc34](https://github.com/this-is-tobi/rta-plugins/commit/549dc34d029dceb140d07c4928488ac36656ef3d))


### Bug Fixes

* **cnpg:** all-namespaces declares which input it widens ([31812bb](https://github.com/this-is-tobi/rta-plugins/commit/31812bbe97e7acc9c1051d0be99ab1ec2104f9e2))
* **kube:** a namespace beside all-namespaces says where the namespace may have come from ([bc50597](https://github.com/this-is-tobi/rta-plugins/commit/bc50597ddf23eb4e1b6bb3a6d0e390a5293fe216))


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.4.2...plugins/cnpg/v0.5.0) (2026-10-13)


### Features

* **cnpg:** backup request takes a plugin backup, resolves the method and checks the store ([8de3af1](https://github.com/this-is-tobi/rta-plugins/commit/8de3af1e4d9424a1fc003088c4075780627950cd))
* **cnpg:** backups and volumes read every namespace, bounded and with a leading scope ([075a7b6](https://github.com/this-is-tobi/rta-plugins/commit/075a7b6e1955ed2c4efbc4cee7fb8796de703a2b))
* **cnpg:** cnpg.backup.show says how a cluster's backups are set up and where they land ([879a1c6](https://github.com/this-is-tobi/rta-plugins/commit/879a1c63b5ae9cf056df8e36e1a9e8713c237288))


### Bug Fixes

* **cnpg:** a refusal names the resource and verb refused, and a missing CRD is not an operator ([1524ad2](https://github.com/this-is-tobi/rta-plugins/commit/1524ad22ab9b3abf39477c42f6a75f59678d2494))
* **cnpg:** status does not claim no backup succeeded where the resource cannot say ([3c0dd57](https://github.com/this-is-tobi/rta-plugins/commit/3c0dd5757c8031d4c1672cf331b9b44954b87d78))


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.4.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.4.1...plugins/cnpg/v0.4.2) (2026-10-12)


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.4.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.4.0...plugins/cnpg/v0.4.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.3.1...plugins/cnpg/v0.4.0) (2026-10-06)


### Features

* **cnpg:** an agent reads a short text for status, backup.request and storage ([db439e6](https://github.com/this-is-tobi/rta-plugins/commit/db439e68460de0a141b9df34fd08cfd542b7a734))
* **cnpg:** search words, examples and kubectl's own -n, -A and -c ([4d40a52](https://github.com/this-is-tobi/rta-plugins/commit/4d40a523dc9c40086de61b384bb85c4f473730e5))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.3.0...plugins/cnpg/v0.3.1) (2026-10-05)


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.23...plugins/cnpg/v0.3.0) (2026-10-04)


### Features

* **cnpg:** the status of a cluster with replicas says where their lag and positions are read ([da73e23](https://github.com/this-is-tobi/rta-plugins/commit/da73e2317eb74954c1e8156d5701b5c04e6e1dad))


### Bug Fixes

* **cnpg:** a cluster that does not answer and a missing context say what to try ([8bfbbbe](https://github.com/this-is-tobi/rta-plugins/commit/8bfbbbe7f4311e8117db99d75bda2e3ebcd6af83))
* **cnpg:** the kubectl commands a failure offers ask the context the call read ([9adad9d](https://github.com/this-is-tobi/rta-plugins/commit/9adad9def98c2e6197b40c840a26645e95b33d4d))
* **cnpg:** the listing a call with no cluster named offers reaches the context it was made in ([55f2de8](https://github.com/this-is-tobi/rta-plugins/commit/55f2de8f8c01ffcaea0528468de61a302295e8b0))
* **cnpg:** the listings a missing cluster or a bad create answer offers reach the cluster read ([e24eda0](https://github.com/this-is-tobi/rta-plugins/commit/e24eda0cc7e586a26602658e30d579378609f724))
* **cnpg:** the namespace input is not "to read" on the one call that writes ([06f4785](https://github.com/this-is-tobi/rta-plugins/commit/06f47858f2ff32598465d0d1287932721e8b8212))


### Code Refactoring

* **cnpg:** the calls a message hands over give the profile and the context with the SDK's ([ffb0319](https://github.com/this-is-tobi/rta-plugins/commit/ffb0319d6f45e64bab97136f44bb1c7935c9ab78))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.2.23](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.22...plugins/cnpg/v0.2.23) (2026-10-03)


### Bug Fixes

* **cnpg:** a call a receipt or a hint names carries the profile its call came through ([4631484](https://github.com/this-is-tobi/rta-plugins/commit/46314844eaf658b932c29d530bc3bf74b606e812))


### Code Refactoring

* **cnpg:** a method hint gives the method as rta's SDK spells an input and its value ([4494b02](https://github.com/this-is-tobi/rta-plugins/commit/4494b02cead152f8eb1574fc1211d209376c8867))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.2.22](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.21...plugins/cnpg/v0.2.22) (2026-09-29)


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.2.21](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.20...plugins/cnpg/v0.2.21) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.2.20](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.19...plugins/cnpg/v0.2.20) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.2.19](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.18...plugins/cnpg/v0.2.19) (2026-09-28)


### Bug Fixes

* **cnpg:** a backup receipt's watch line gives the cluster and namespace as the listing takes them ([bebc129](https://github.com/this-is-tobi/rta-plugins/commit/bebc129a9fc933ed04661c4575fe07ba9f2127f8))
* **cnpg:** a call a hint names reads the cluster in the namespace and context it was found in ([18e93f1](https://github.com/this-is-tobi/rta-plugins/commit/18e93f1da1af1ca46881c5e41e2f3ea8d72aa4cb))
* **cnpg:** a message names capabilities and inputs the way its reader's surface gives them ([38a7182](https://github.com/this-is-tobi/rta-plugins/commit/38a7182800372286873f550fe5bf8ebc326377b0))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.2.18](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.17...plugins/cnpg/v0.2.18) (2026-09-27)


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.2.17](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.16...plugins/cnpg/v0.2.17) (2026-09-26)


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.2.16](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.15...plugins/cnpg/v0.2.16) (2026-09-22)


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.2.15](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.14...plugins/cnpg/v0.2.15) (2026-09-21)


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.2.14](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.13...plugins/cnpg/v0.2.14) (2026-09-20)


### Bug Fixes

* **cnpg:** a certificate expiry that could not be read is said, not skipped ([7c606f6](https://github.com/this-is-tobi/rta-plugins/commit/7c606f6bd184d5c91c6b31e57d0a66220f5783e1))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.2.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.12...plugins/cnpg/v0.2.13) (2026-09-19)


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.2.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.11...plugins/cnpg/v0.2.12) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.2.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.10...plugins/cnpg/v0.2.11) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.2.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.9...plugins/cnpg/v0.2.10) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## [0.2.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.8...plugins/cnpg/v0.2.9) (2026-09-13)


### Dependencies

* every plugin builds against rta v0.18.0 ([bc1a072](https://github.com/this-is-tobi/rta-plugins/commit/bc1a0726f923dea40b71355ffabb5395eef9f827))

## [0.2.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.7...plugins/cnpg/v0.2.8) (2026-09-11)


### Dependencies

* every plugin builds against rta v0.17.0 ([0280b69](https://github.com/this-is-tobi/rta-plugins/commit/0280b699951f4b1c85a5c125f8c01789a65062a5))

## [0.2.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.6...plugins/cnpg/v0.2.7) (2026-09-09)


### Dependencies

* every plugin builds against rta v0.16.0 ([587bb90](https://github.com/this-is-tobi/rta-plugins/commit/587bb9059aa623bab8a88a9b5556f0c6f5320037))

## [0.2.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.5...plugins/cnpg/v0.2.6) (2026-09-08)


### Dependencies

* every plugin builds against rta v0.15.0 ([a8203b7](https://github.com/this-is-tobi/rta-plugins/commit/a8203b7c0377c3c9440dd1940a34d74679840270))

## [0.2.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.4...plugins/cnpg/v0.2.5) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.14.0 ([4165a34](https://github.com/this-is-tobi/rta-plugins/commit/4165a3402bcbcbb4065a292d74942ebaa96950b2))

## [0.2.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.3...plugins/cnpg/v0.2.4) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.13.0 ([5b90f0f](https://github.com/this-is-tobi/rta-plugins/commit/5b90f0fa7f7ab18769820df68d51cee0041fe3cd))

## [0.2.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.2...plugins/cnpg/v0.2.3) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.12.0 ([887d933](https://github.com/this-is-tobi/rta-plugins/commit/887d933329fad6206abdcd576ebe509915c46931))

## [0.2.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.1...plugins/cnpg/v0.2.2) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.11.0 ([e2a63c9](https://github.com/this-is-tobi/rta-plugins/commit/e2a63c9e32dfa8f8a969ea47ee77a8a5540af691))

## [0.2.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.2.0...plugins/cnpg/v0.2.1) (2026-09-05)


### Dependencies

* every plugin builds against rta v0.10.0 ([f3dd4b3](https://github.com/this-is-tobi/rta-plugins/commit/f3dd4b32fe9ac781906511658718d80329192f07))
* every plugin builds against rta v0.9.0 ([55d5047](https://github.com/this-is-tobi/rta-plugins/commit/55d504748e26a08aa25bcb300d90a136fbab7395))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/cnpg/v0.1.0...plugins/cnpg/v0.2.0) (2026-09-05)


### Features

* every preference an operator would set once is a config key ([a9f77b0](https://github.com/this-is-tobi/rta-plugins/commit/a9f77b0cd0f77ed080809d576e9a09027a0913ec))
* the scope a call works in is a flag a profile can carry ([763fe58](https://github.com/this-is-tobi/rta-plugins/commit/763fe58bdcacfd3a677e491af99c8c42ef2a5d3f))


### Dependencies

* every plugin builds against rta at its own name ([cc611ce](https://github.com/this-is-tobi/rta-plugins/commit/cc611ce000918ec4309ee33cfc6e4ee8315c69cd))

## 0.1.0 (2026-09-04)


### Dependencies

* the plugins become modules of this repository, pinned to rta v0.6.0 ([0428e9d](https://github.com/this-is-tobi/rta-plugins/commit/0428e9d8fda18d74bc1e76ecf1ffb5d5469d853c))
