# Changelog

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.16.2...plugins/docker/v0.17.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.16.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.16.1...plugins/docker/v0.16.2) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.16.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.16.0...plugins/docker/v0.16.1) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.15.5...plugins/docker/v0.16.0) (2026-12-30)


### Features

* **docker:** one container has a page that says how it is and why ([40215ed](https://github.com/this-is-tobi/rta-plugins/commit/40215edc2848b62d2f6f61919df7481d01d7cae6))
* **docker:** the log of a container is read, behind a grant on it ([d7d0809](https://github.com/this-is-tobi/rta-plugins/commit/d7d0809a3b05b1ff17ff5b06e430514a0fb164ba))
* **docker:** the volumes, the biggest first, with the containers that use them ([ccda0e4](https://github.com/this-is-tobi/rta-plugins/commit/ccda0e44a5dc63fc063179a698f56a4fb711a77c))


### Bug Fixes

* **docker:** a container that docker keeps starting again fails in the list too ([943ac23](https://github.com/this-is-tobi/rta-plugins/commit/943ac238e79950275b66b2bfdbf2d1eeb1143eb4))
* **kube,cnpg,docker,terraform:** a program left running does not hold the answer ([ce207e6](https://github.com/this-is-tobi/rta-plugins/commit/ce207e63c6fa031beedae50835440b8334b26c87))


### Code Refactoring

* **docker:** a container is judged by its facts and not by its row of ps ([0a5d93d](https://github.com/this-is-tobi/rta-plugins/commit/0a5d93d1b33e64cce0db67371ab38a49d16873d5))


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.15.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.15.4...plugins/docker/v0.15.5) (2026-12-29)


### Bug Fixes

* **docker:** list the dangling images, and only those ([5c6835f](https://github.com/this-is-tobi/rta-plugins/commit/5c6835f430a9ff27fa631e2684423b2481747a14))

## [0.15.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.15.3...plugins/docker/v0.15.4) (2026-12-29)


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.15.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.15.2...plugins/docker/v0.15.3) (2026-12-29)


### Bug Fixes

* **docker:** a container name that docker reads as another one is refused ([6af6943](https://github.com/this-is-tobi/rta-plugins/commit/6af69438463b9df0a75e5813c7cf3c65fde1118b))
* **docker:** the container shown is the one removed, restarted or stopped ([2367162](https://github.com/this-is-tobi/rta-plugins/commit/2367162be9ce04e5b88244487033a813d96e9953))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.15.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.15.1...plugins/docker/v0.15.2) (2026-12-28)


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.15.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.15.0...plugins/docker/v0.15.1) (2026-12-27)


### Bug Fixes

* **docker:** a failure is docker's error and not the warning before it ([97bdf52](https://github.com/this-is-tobi/rta-plugins/commit/97bdf520c32aeb8245a620d7a538629796596a2e))
* **docker:** no container is stopped or removed in a context nobody chose ([7272f05](https://github.com/this-is-tobi/rta-plugins/commit/7272f05de46e1c0243c586b295eae10bd3d4c588))


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.14.2...plugins/docker/v0.15.0) (2026-12-26)


### Features

* **docker:** a container's state and its health say how they stand ([00761d6](https://github.com/this-is-tobi/rta-plugins/commit/00761d60fb70c3e152aa84a870d30820a21b9c87))

## [0.14.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.14.1...plugins/docker/v0.14.2) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.14.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.14.0...plugins/docker/v0.14.1) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.13.1...plugins/docker/v0.14.0) (2026-12-25)


### Features

* **docker:** the values a container's page masks are revealed from it ([634a7ab](https://github.com/this-is-tobi/rta-plugins/commit/634a7ab38acfcc94d6c0b4fe3cf29913e5dcfe53))
* **docker:** x on a container opens the page of its removal at once ([4784fa5](https://github.com/this-is-tobi/rta-plugins/commit/4784fa5e61fe1c78385954ee217a589d6ed9ab50))


### Bug Fixes

* **docker:** a refused daemon says what to do about it ([d0a114c](https://github.com/this-is-tobi/rta-plugins/commit/d0a114c23ce1026ae6b68bf1475c1dbd97f0ca7c))
* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.13.0...plugins/docker/v0.13.1) (2026-12-24)


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.12.0...plugins/docker/v0.13.0) (2026-12-24)


### Features

* **docker:** a machine without docker says what would fill the overview's tile in ([812cbaa](https://github.com/this-is-tobi/rta-plugins/commit/812cbaa751d561b3c696fae15d37362f625110fe))
* **docker:** restart, stop and remove the container of a row ([b035bfe](https://github.com/this-is-tobi/rta-plugins/commit/b035bfe2be197c5493f3ebdb7022eb130704999a))


### Bug Fixes

* **docker:** a container another one links to is listed under its own name ([738ff19](https://github.com/this-is-tobi/rta-plugins/commit/738ff1990f970f5cd6c1b37c69c0eeb0c3344eb6))
* **docker:** a container called "failed" is not drawn as a failure on its own page ([eb348c9](https://github.com/this-is-tobi/rta-plugins/commit/eb348c90ab0a395ccd6ffd1a85f58a6e65b363ce))
* **docker:** a stop of a container that is not running says there is nothing to stop ([3d8814a](https://github.com/this-is-tobi/rta-plugins/commit/3d8814a19e05d21361b3ae18842c3c37e8bc3ddc))
* **docker:** the networks of a container keep their order ([6a754cf](https://github.com/this-is-tobi/rta-plugins/commit/6a754cf07711adeb32384ea0b96792f897d64eee))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.11.2...plugins/docker/v0.12.0) (2026-12-23)


### Features

* **docker:** the overview catches a crash loop and an OOM kill in running containers ([de7ea09](https://github.com/this-is-tobi/rta-plugins/commit/de7ea093bd353f31a3e68c9255fd36fb58a1a186))


### Bug Fixes

* **docker:** a container never started is news for a day, not for ever ([846c4b8](https://github.com/this-is-tobi/rta-plugins/commit/846c4b8211d13f33345b2fd4980bf5d5451ab0d2))
* **docker:** an exit is news for a day, not for ever ([80f7d17](https://github.com/this-is-tobi/rta-plugins/commit/80f7d176963dd3881d5e781e8f34139505c36f21))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.11.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.11.1...plugins/docker/v0.11.2) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.11.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.11.0...plugins/docker/v0.11.1) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.10.1...plugins/docker/v0.11.0) (2026-12-22)


### Features

* **docker:** keep a container's name and how it is on a narrow terminal ([d77cdaf](https://github.com/this-is-tobi/rta-plugins/commit/d77cdaf7134450a2b0f81324b394486418d8dd8e))


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.10.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.10.0...plugins/docker/v0.10.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.9.4...plugins/docker/v0.10.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.9.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.9.3...plugins/docker/v0.9.4) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.9.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.9.2...plugins/docker/v0.9.3) (2026-12-20)


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.9.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.9.1...plugins/docker/v0.9.2) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.9.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.9.0...plugins/docker/v0.9.1) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.8.0...plugins/docker/v0.9.0) (2026-12-18)


### Features

* **docker:** i on a container opens inspect for it ([ef05b9b](https://github.com/this-is-tobi/rta-plugins/commit/ef05b9b50c2c715f7a30564749fc680e450d6a7e))


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.13...plugins/docker/v0.8.0) (2026-12-15)


### Features

* **docker:** the declaration names docker, the program every call runs ([700ae39](https://github.com/this-is-tobi/rta-plugins/commit/700ae391817ba07795461be6dd10bb1ba0344b3f))


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.7.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.12...plugins/docker/v0.7.13) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.7.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.11...plugins/docker/v0.7.12) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.7.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.10...plugins/docker/v0.7.11) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.7.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.9...plugins/docker/v0.7.10) (2026-11-28)


### Dependencies

* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.7.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.8...plugins/docker/v0.7.9) (2026-11-16)


### Dependencies

* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.7.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.7...plugins/docker/v0.7.8) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.7.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.6...plugins/docker/v0.7.7) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.7.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.5...plugins/docker/v0.7.6) (2026-11-12)


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))
* docker and the README renderer build against rta v0.60.0 ([a50b10d](https://github.com/this-is-tobi/rta-plugins/commit/a50b10d17435f020b7bd94e3e756da3b95d6f934))

## [0.7.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.4...plugins/docker/v0.7.5) (2026-11-07)


### Dependencies

* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.7.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.3...plugins/docker/v0.7.4) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.7.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.2...plugins/docker/v0.7.3) (2026-11-02)


### Dependencies

* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.7.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.1...plugins/docker/v0.7.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.7.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.7.0...plugins/docker/v0.7.1) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.6.2...plugins/docker/v0.7.0) (2026-11-01)


### Features

* **docker:** an image's and a disk kind's size carry their bytes ([5b294da](https://github.com/this-is-tobi/rta-plugins/commit/5b294dac3d11a4faa0a46930a978c8d16ff12507))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.6.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.6.1...plugins/docker/v0.6.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.6.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.6.0...plugins/docker/v0.6.1) (2026-10-31)


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.5.4...plugins/docker/v0.6.0) (2026-10-26)


### Features

* **docker:** a refusal of one input names it ([9f0d440](https://github.com/this-is-tobi/rta-plugins/commit/9f0d44043915dcafea137d7045ed94ff5d7d7d99))


### Bug Fixes

* **docker:** an agent's stop of a name docker is never asked about is refused as the name ([3510d02](https://github.com/this-is-tobi/rta-plugins/commit/3510d02ab7d79c8e642f13d627343341f673c8a4))
* **docker:** inspect asks for a container, never an image of the same name ([bed0ead](https://github.com/this-is-tobi/rta-plugins/commit/bed0eadcb626ec91c8bd7f3e4a2b8c44d58d9d56))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.5.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.5.3...plugins/docker/v0.5.4) (2026-10-26)


### Bug Fixes

* **docker:** stopping a container started to remove itself says it is gone; an agent is refused ([2a5d95e](https://github.com/this-is-tobi/rta-plugins/commit/2a5d95eb7a748ccc28d819d1d709eda77c83e771))


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.5.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.5.2...plugins/docker/v0.5.3) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.5.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.5.1...plugins/docker/v0.5.2) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.5.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.5.0...plugins/docker/v0.5.1) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.4.1...plugins/docker/v0.5.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **docker:** lead the overview with its verdict, rank what is wrong and report the real disk

### Features

* **docker:** lead the overview with its verdict, rank what is wrong and report the real disk ([f0f1091](https://github.com/this-is-tobi/rta-plugins/commit/f0f10916a2c85828614a926126747897e9cec0ba))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.4.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.4.0...plugins/docker/v0.4.1) (2026-10-18)


### Bug Fixes

* **docker:** say the daemon was never contacted or refused when that is what happened ([29a6dd3](https://github.com/this-is-tobi/rta-plugins/commit/29a6dd3aa1618fca883b3c3d0659702c014c7e30))
* **docker:** see a container failing its healthcheck on a CLI whose ps has no health field ([3569fce](https://github.com/this-is-tobi/rta-plugins/commit/3569fcec23b4643866a6040436864068a89972f8))


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.8...plugins/docker/v0.4.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **docker:** an empty environment is its table, and the empty listings say what they are

### Bug Fixes

* **docker:** an empty environment is its table, and the empty listings say what they are ([1920cbf](https://github.com/this-is-tobi/rta-plugins/commit/1920cbf457b0752b28cf58a05b908924095dfcc5))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.3.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.7...plugins/docker/v0.3.8) (2026-10-17)


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.3.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.6...plugins/docker/v0.3.7) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.3.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.5...plugins/docker/v0.3.6) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.3.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.4...plugins/docker/v0.3.5) (2026-10-15)


### Bug Fixes

* **docker:** a restart is not declared idempotent ([9e0f742](https://github.com/this-is-tobi/rta-plugins/commit/9e0f742114f69abed18a4cd478e36996a289640f))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.3.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.3...plugins/docker/v0.3.4) (2026-10-14)


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.3.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.2...plugins/docker/v0.3.3) (2026-10-13)


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.3.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.1...plugins/docker/v0.3.2) (2026-10-12)


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.3.0...plugins/docker/v0.3.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.25...plugins/docker/v0.3.0) (2026-10-06)


### Features

* **docker:** container.env hands a container's environment back as set, a grant of its own ([640d130](https://github.com/this-is-tobi/rta-plugins/commit/640d130aff986da7b8e03cf7f40617caea9249a1))
* **docker:** search words, examples and docker ps's -a ([1840902](https://github.com/this-is-tobi/rta-plugins/commit/1840902419a4650fc83e533eab23e35c1d68009d))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.2.25](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.24...plugins/docker/v0.2.25) (2026-10-05)


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.2.24](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.23...plugins/docker/v0.2.24) (2026-10-04)


### Bug Fixes

* **docker:** a container not found names the daemon and the profile, and its listing reaches them ([6105931](https://github.com/this-is-tobi/rta-plugins/commit/6105931f344cef3b8eef7835350699e8c94e1360))
* **docker:** a daemon that does not answer names the settings the way the reader gives them ([13ed663](https://github.com/this-is-tobi/rta-plugins/commit/13ed663e327407744b48132b1e8a92e441320b7a))
* **docker:** docker.container.inspect says an environment's values come back masked ([b1cee08](https://github.com/this-is-tobi/rta-plugins/commit/b1cee08ce214bea4d6dd464bb64c3319e18c96d8))
* **docker:** the check a daemon that does not answer offers asks that daemon ([b33e8b0](https://github.com/this-is-tobi/rta-plugins/commit/b33e8b064a506ff57c4017237f02e3a01540e34d))
* **docker:** the line that starts a stopped container again names its daemon and quotes its words ([9e37897](https://github.com/this-is-tobi/rta-plugins/commit/9e378970b74a7852718a6edd4da537880a5becaf))
* **docker:** the overview names an unhealthy container for its health, not its running state ([d69be7a](https://github.com/this-is-tobi/rta-plugins/commit/d69be7aa17b4b0688c97b860ae1af5ccb2929fa9))


### Code Refactoring

* **docker:** the calls a message hands over give the profile and the daemon with the SDK's ([2bc2ced](https://github.com/this-is-tobi/rta-plugins/commit/2bc2ced1f16ef8f02b63e47b63abc47d36cc30e0))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.2.23](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.22...plugins/docker/v0.2.23) (2026-10-03)


### Bug Fixes

* **docker:** the stop a running container's removal offers reaches the daemon it read ([e881f44](https://github.com/this-is-tobi/rta-plugins/commit/e881f443390ee595e33aead889c3f6e4c2d55dac))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.2.22](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.21...plugins/docker/v0.2.22) (2026-09-29)


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.2.21](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.20...plugins/docker/v0.2.21) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.2.20](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.19...plugins/docker/v0.2.20) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.2.19](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.18...plugins/docker/v0.2.19) (2026-09-28)


### Bug Fixes

* **docker:** a message names the next call the way its reader's surface makes it ([31edbd0](https://github.com/this-is-tobi/rta-plugins/commit/31edbd0907a393a8cdb4e04cd78de1b287cf0d44))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.2.18](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.17...plugins/docker/v0.2.18) (2026-09-27)


### Code Refactoring

* **docker:** the image total goes to format.Bytes as the int64 it is summed in ([3cce2a0](https://github.com/this-is-tobi/rta-plugins/commit/3cce2a007f39429c4d5442c7dc14472b15f39a3b))


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.2.17](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.16...plugins/docker/v0.2.17) (2026-09-26)


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.2.16](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.15...plugins/docker/v0.2.16) (2026-09-22)


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.2.15](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.14...plugins/docker/v0.2.15) (2026-09-21)


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.2.14](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.13...plugins/docker/v0.2.14) (2026-09-20)


### Bug Fixes

* **docker:** overview says the image query failed, instead of dropping the line ([e2e919e](https://github.com/this-is-tobi/rta-plugins/commit/e2e919ebfc190b6594c65f1cf6980a98167995da))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.2.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.12...plugins/docker/v0.2.13) (2026-09-19)


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.2.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.11...plugins/docker/v0.2.12) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.2.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.10...plugins/docker/v0.2.11) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.2.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.9...plugins/docker/v0.2.10) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## [0.2.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.8...plugins/docker/v0.2.9) (2026-09-13)


### Dependencies

* every plugin builds against rta v0.18.0 ([bc1a072](https://github.com/this-is-tobi/rta-plugins/commit/bc1a0726f923dea40b71355ffabb5395eef9f827))

## [0.2.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.7...plugins/docker/v0.2.8) (2026-09-11)


### Dependencies

* every plugin builds against rta v0.17.0 ([0280b69](https://github.com/this-is-tobi/rta-plugins/commit/0280b699951f4b1c85a5c125f8c01789a65062a5))

## [0.2.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.6...plugins/docker/v0.2.7) (2026-09-09)


### Dependencies

* every plugin builds against rta v0.16.0 ([587bb90](https://github.com/this-is-tobi/rta-plugins/commit/587bb9059aa623bab8a88a9b5556f0c6f5320037))

## [0.2.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.5...plugins/docker/v0.2.6) (2026-09-08)


### Dependencies

* every plugin builds against rta v0.15.0 ([a8203b7](https://github.com/this-is-tobi/rta-plugins/commit/a8203b7c0377c3c9440dd1940a34d74679840270))

## [0.2.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.4...plugins/docker/v0.2.5) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.14.0 ([4165a34](https://github.com/this-is-tobi/rta-plugins/commit/4165a3402bcbcbb4065a292d74942ebaa96950b2))

## [0.2.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.3...plugins/docker/v0.2.4) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.13.0 ([5b90f0f](https://github.com/this-is-tobi/rta-plugins/commit/5b90f0fa7f7ab18769820df68d51cee0041fe3cd))

## [0.2.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.2...plugins/docker/v0.2.3) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.12.0 ([887d933](https://github.com/this-is-tobi/rta-plugins/commit/887d933329fad6206abdcd576ebe509915c46931))

## [0.2.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.1...plugins/docker/v0.2.2) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.11.0 ([e2a63c9](https://github.com/this-is-tobi/rta-plugins/commit/e2a63c9e32dfa8f8a969ea47ee77a8a5540af691))

## [0.2.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.2.0...plugins/docker/v0.2.1) (2026-09-05)


### Dependencies

* every plugin builds against rta v0.10.0 ([f3dd4b3](https://github.com/this-is-tobi/rta-plugins/commit/f3dd4b32fe9ac781906511658718d80329192f07))
* every plugin builds against rta v0.9.0 ([55d5047](https://github.com/this-is-tobi/rta-plugins/commit/55d504748e26a08aa25bcb300d90a136fbab7395))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/docker/v0.1.0...plugins/docker/v0.2.0) (2026-09-05)


### Features

* every preference an operator would set once is a config key ([a9f77b0](https://github.com/this-is-tobi/rta-plugins/commit/a9f77b0cd0f77ed080809d576e9a09027a0913ec))


### Dependencies

* every plugin builds against rta at its own name ([cc611ce](https://github.com/this-is-tobi/rta-plugins/commit/cc611ce000918ec4309ee33cfc6e4ee8315c69cd))

## 0.1.0 (2026-09-04)


### Dependencies

* the plugins become modules of this repository, pinned to rta v0.6.0 ([0428e9d](https://github.com/this-is-tobi/rta-plugins/commit/0428e9d8fda18d74bc1e76ecf1ffb5d5469d853c))
