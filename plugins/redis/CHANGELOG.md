# Changelog

## [0.20.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.19.1...plugins/redis/v0.20.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Bug Fixes

* a refused password is looked for where the call reads it ([94e3ba2](https://github.com/this-is-tobi/rta-plugins/commit/94e3ba2356ed2e6bb6b538f1cdb179d17208f374))


### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.19.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.19.0...plugins/redis/v0.19.1) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.19.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.18.1...plugins/redis/v0.19.0) (2026-12-30)


### Features

* **redis:** a page for one key that says everything but what it holds ([094efa2](https://github.com/this-is-tobi/rta-plugins/commit/094efa251f1edc1dec80757c712507f1ca769c08))


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.18.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.18.0...plugins/redis/v0.18.1) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.18.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.17.4...plugins/redis/v0.18.0) (2026-12-29)


### Features

* **redis:** show what a stream holds ([48c810f](https://github.com/this-is-tobi/rta-plugins/commit/48c810fa259130edfc86116689b095dbf87ea940))


### Bug Fixes

* **mysql:** give a view no rows, and a large double its exponent ([a205817](https://github.com/this-is-tobi/rta-plugins/commit/a205817c3e44d1929c4b617f5b7834fa3650bbee))
* **redis:** say no RDB was saved, and which key a leaf is ([a6ec7be](https://github.com/this-is-tobi/rta-plugins/commit/a6ec7be7f14ebea8a10f0be3555aa0709b075e7f))
* **redis:** sign in as the user that is named, with or without a password ([3a9c798](https://github.com/this-is-tobi/rta-plugins/commit/3a9c79850450a0935837968f3ca7777208f07622))

## [0.17.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.17.3...plugins/redis/v0.17.4) (2026-12-29)


### Bug Fixes

* **redis:** a cell with nothing in it is empty ([38c1132](https://github.com/this-is-tobi/rta-plugins/commit/38c11321a498ec36c16408b2eca511a99b527fb8))


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.17.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.17.2...plugins/redis/v0.17.3) (2026-12-29)


### Bug Fixes

* **redis:** a key listing ends though the server never ends the walk ([47501f0](https://github.com/this-is-tobi/rta-plugins/commit/47501f0d28f70a3c44573da7c239e200069574a4))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.17.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.17.1...plugins/redis/v0.17.2) (2026-12-28)


### Code Refactoring

* **redis:** the port and the address a server is bound to are the Service's to say ([5b9e3d1](https://github.com/this-is-tobi/rta-plugins/commit/5b9e3d15c06a9d993481436604f3578435c4683b))


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.17.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.17.0...plugins/redis/v0.17.1) (2026-12-27)


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.16.4...plugins/redis/v0.17.0) (2026-12-26)


### Features

* **redis:** a save or a rewrite under way is told from one that ended ([89f8ecd](https://github.com/this-is-tobi/rta-plugins/commit/89f8ecd23f67d9b9f19c77d8ebaf4c562d8eed56))

## [0.16.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.16.3...plugins/redis/v0.16.4) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.16.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.16.2...plugins/redis/v0.16.3) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.16.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.16.1...plugins/redis/v0.16.2) (2026-12-25)


### Bug Fixes

* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))
* **redis:** a list cut short says so in a field, and no row stands for the rest ([8a518ca](https://github.com/this-is-tobi/rta-plugins/commit/8a518ca56a86d2b9a31d230076e2249208d7b1b2))
* **redis:** a member count the server refused is not none ([bb9d907](https://github.com/this-is-tobi/rta-plugins/commit/bb9d907ed4e7846537f827e4383ac6f1bb869267))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.16.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.16.0...plugins/redis/v0.16.1) (2026-12-24)


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.15.0...plugins/redis/v0.16.0) (2026-12-24)


### Features

* **redis:** the value of a key is drawn in the language it is written in ([3991fc7](https://github.com/this-is-tobi/rta-plugins/commit/3991fc7c8e3ab15500addc1bbbb4d02d5addf330))
* **redis:** v on a listed key reveals what it holds ([c82316e](https://github.com/this-is-tobi/rta-plugins/commit/c82316e367d2800148ac7f9fa82cfb8697e7caaf))


### Bug Fixes

* **redis:** a directive's value is not coloured as a verdict ([d4e34cf](https://github.com/this-is-tobi/rta-plugins/commit/d4e34cf84bd5a2111b5770a9d79ed50e39dca997))
* **redis:** a value that is not text is shown, where the call failed ([600ad00](https://github.com/this-is-tobi/rta-plugins/commit/600ad000cebdaa9a0a47707041f157eb6262a669))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.14.0...plugins/redis/v0.15.0) (2026-12-23)


### Features

* **redis:** a server that is loading says how far it is ([95357bb](https://github.com/this-is-tobi/rta-plugins/commit/95357bb8a905004e6d8545e2c6eb51e90e7d40b2))
* **redis:** the overview says when the cluster this node belongs to is down ([ff5204e](https://github.com/this-is-tobi/rta-plugins/commit/ff5204e2458ef6df7be8f5518ea5145717ce8455))


### Bug Fixes

* **redis:** a lost AOF write is a failure on the overview ([fb1194d](https://github.com/this-is-tobi/rta-plugins/commit/fb1194de625ebe707f8b720e5357be90d1515268))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.13.1...plugins/redis/v0.14.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **redis:** some refusals changed their codes. An unreadable cert-file or key-file is redis.tls.cert.unreadable or redis.tls.key.unreadable, not redis.tls.pair.invalid. An address holding a scheme, a user or anything beside a host and a port is redis.address.invalid, not redis.host.unknown: write host[:port] in address and the credential in username and password. A port written as a service name is refused the same way: write its number. A signature algorithm that is refused is redis.tls.rejected, not redis.conn.failed.

### Features

* **redis:** connect through the SDK's Service ([56a1a48](https://github.com/this-is-tobi/rta-plugins/commit/56a1a484773b84e9169852c902651204f9743b24))


### Bug Fixes

* **redis:** a hang-up on a TLS call no longer says to turn TLS on ([5c5e8fd](https://github.com/this-is-tobi/rta-plugins/commit/5c5e8fdf40a228e5ecbe79a6ddc19107a9127c10))
* **redis:** a server's answer to AUTH is not repeated with the password in it ([3ed1899](https://github.com/this-is-tobi/rta-plugins/commit/3ed18991a667043d8fe1718db3b309bfa8d789d7))


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.13.0...plugins/redis/v0.13.1) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.12.1...plugins/redis/v0.13.0) (2026-12-22)


### Features

* **redis:** read a slow command by the command and a client by its address ([4e675e2](https://github.com/this-is-tobi/rta-plugins/commit/4e675e2cb9dd92ea12a2fcd284c4b801d1c94fe4))


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.12.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.12.0...plugins/redis/v0.12.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.11.2...plugins/redis/v0.12.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.11.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.11.1...plugins/redis/v0.11.2) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.11.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.11.0...plugins/redis/v0.11.1) (2026-12-20)


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.10...plugins/redis/v0.11.0) (2026-12-19)


### Features

* **redis:** a call on a key's drawing is handed the call on the key ([6dfe949](https://github.com/this-is-tobi/rta-plugins/commit/6dfe9494fef53f64bf0fff078740669d2ecdb80c))


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.10.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.9...plugins/redis/v0.10.10) (2026-12-19)


### Bug Fixes

* **redis:** key and client lists hand each name over as it is ([7bfcbd8](https://github.com/this-is-tobi/rta-plugins/commit/7bfcbd89041eed4c5f80d8c14cba39afda2ea81e))


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.10.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.8...plugins/redis/v0.10.9) (2026-12-18)


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.10.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.7...plugins/redis/v0.10.8) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.10.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.6...plugins/redis/v0.10.7) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.10.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.5...plugins/redis/v0.10.6) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.10.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.4...plugins/redis/v0.10.5) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.10.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.3...plugins/redis/v0.10.4) (2026-11-28)


### Dependencies

* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.10.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.2...plugins/redis/v0.10.3) (2026-11-16)


### Dependencies

* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.10.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.1...plugins/redis/v0.10.2) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.10.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.10.0...plugins/redis/v0.10.1) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.9.5...plugins/redis/v0.10.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* **redis:** plugins.redis.limit is key.list.limit or key.tree.limit.

### Features

* **redis:** each listing's limit is a key of its own, on rta v0.60.0 ([26bbfc4](https://github.com/this-is-tobi/rta-plugins/commit/26bbfc4e8833437ba2b4a9bbd9e104379920285f))


### Bug Fixes

* a ca-file is said to replace this machine's trust store, as it does ([464d55f](https://github.com/this-is-tobi/rta-plugins/commit/464d55fd65c64e95a218f1d58a7ed83fa446e365))
* **redis:** a client key given alone asks for tls, as a certificate does ([05f9bea](https://github.com/this-is-tobi/rta-plugins/commit/05f9beaaff98f2d89e58db0bb08c374ff4ca84db))
* **redis:** a key SCAN returns twice is counted once ([d8a76b9](https://github.com/this-is-tobi/rta-plugins/commit/d8a76b920ba746b6cfd250b141b512a2267fe2b6))
* **redis:** a key that is also a level is drawn as both ([a3d8e8c](https://github.com/this-is-tobi/rta-plugins/commit/a3d8e8c8ffa6caad41e3937e8268a5aadc6f7d39))


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))

## [0.9.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.9.4...plugins/redis/v0.9.5) (2026-11-07)


### Dependencies

* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.9.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.9.3...plugins/redis/v0.9.4) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.9.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.9.2...plugins/redis/v0.9.3) (2026-11-02)


### Dependencies

* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.9.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.9.1...plugins/redis/v0.9.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.9.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.9.0...plugins/redis/v0.9.1) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.8.2...plugins/redis/v0.9.0) (2026-11-01)


### Features

* **redis:** memory, the slow log, client times and replica distances carry their values ([6794e56](https://github.com/this-is-tobi/rta-plugins/commit/6794e5620333f4401f6d5e0fd1126a0c4e4998ad))


### Bug Fixes

* **redis:** a save in progress reads "saving" ([ed2c5e5](https://github.com/this-is-tobi/rta-plugins/commit/ed2c5e50ed9703b2545624f38d98a5ef819bc8b9))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.8.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.8.1...plugins/redis/v0.8.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.8.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.8.0...plugins/redis/v0.8.1) (2026-10-31)


### Bug Fixes

* a hint marks the placeholder it names, which rta 0.52 would otherwise quote ([68242e2](https://github.com/this-is-tobi/rta-plugins/commit/68242e26fb2e3c313fbbad64a907f4d86381dec6))


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.7.3...plugins/redis/v0.8.0) (2026-10-26)


### Features

* **redis:** a refusal of one input names it ([736297d](https://github.com/this-is-tobi/rta-plugins/commit/736297d29da0cb68b13a82f7d7e9a02c305990e0))


### Bug Fixes

* **redis:** a password given to a server that has none is told so on Redis 6 and later ([922c7d9](https://github.com/this-is-tobi/rta-plugins/commit/922c7d9130dfde83f02af18d807533a7471bce66))
* **redis:** the sizes a reply announces are held before anything is made to them ([c6410f8](https://github.com/this-is-tobi/rta-plugins/commit/c6410f8c99b51e707a1a5363275c7dc6d648e6fc))


### Code Refactoring

* the plugins read their path inputs with the SDK's plugin.PathInput ([02145de](https://github.com/this-is-tobi/rta-plugins/commit/02145de2e57deab7bc3ea2d22fa1f18796eeddcf))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.7.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.7.2...plugins/redis/v0.7.3) (2026-10-26)


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.7.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.7.1...plugins/redis/v0.7.2) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.7.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.7.0...plugins/redis/v0.7.1) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.6.0...plugins/redis/v0.7.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **redis:** a script or an agent that matches the code of a redis failure against a Redis of 5 or older, with a wrong password, matches `redis.auth.failed` where it matched `redis.server.error`. A Redis of 6 and newer already answered `redis.auth.failed` and is unaffected. The message and the hint are the ones `redis.auth.failed` already had. No README changes, since no declaration names the code.

### Bug Fixes

* **redis:** a wrong password on a Redis before 6 is redis.auth.failed ([e78d97c](https://github.com/this-is-tobi/rta-plugins/commit/e78d97ca7c7fb1634b7e734e0e172c61666bfb3d))


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.5.1...plugins/redis/v0.6.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **redis:** the overview leads with a verdict and fits a tile, the full page is --detail

### Features

* **redis:** the overview leads with a verdict and fits a tile, the full page is --detail ([691dccb](https://github.com/this-is-tobi/rta-plugins/commit/691dccbef7cceeb0316485c9ceab10af8bd2c8f7))


### Bug Fixes

* **redis:** a reason the slow log could not be read stays one line of a tile ([50f9b0a](https://github.com/this-is-tobi/rta-plugins/commit/50f9b0a802efe77a163b2cc4a847724f7ed910c7))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.5.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.5.0...plugins/redis/v0.5.1) (2026-10-18)


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.8...plugins/redis/v0.5.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **redis:** an empty key list or slow log is its table

### Bug Fixes

* **redis:** an empty key list or slow log is its table ([740494d](https://github.com/this-is-tobi/rta-plugins/commit/740494d3a08921d33a0ba90891d1b2b50f54a0db))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.4.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.7...plugins/redis/v0.4.8) (2026-10-17)


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.4.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.6...plugins/redis/v0.4.7) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.4.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.5...plugins/redis/v0.4.6) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.4.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.4...plugins/redis/v0.4.5) (2026-10-15)


### Bug Fixes

* **redis:** a refused connection names the setting to change ([ceb85e2](https://github.com/this-is-tobi/rta-plugins/commit/ceb85e20ccdc01ad8983524f0c6b61f6c8598495))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.4.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.3...plugins/redis/v0.4.4) (2026-10-14)


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.4.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.2...plugins/redis/v0.4.3) (2026-10-13)


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.4.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.1...plugins/redis/v0.4.2) (2026-10-12)


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.4.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.4.0...plugins/redis/v0.4.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.3.1...plugins/redis/v0.4.0) (2026-10-06)


### Features

* **redis:** an agent reads a short text for the overview, cluster and key.get ([e4cdf41](https://github.com/this-is-tobi/rta-plugins/commit/e4cdf41a8c30e1a65b44724d8109c0051e4c5151))
* **redis:** key.get hands the value back as stored, as the reveal it is ([0956f9d](https://github.com/this-is-tobi/rta-plugins/commit/0956f9daf48248315f356407b104c0c98303ff4f))
* **redis:** search words, examples and the short flags a listing is typed with ([61275ca](https://github.com/this-is-tobi/rta-plugins/commit/61275cafda3c8753aa780b5def81d430c0abdf50))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.3.0...plugins/redis/v0.3.1) (2026-10-05)


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.2.0...plugins/redis/v0.3.0) (2026-10-04)


### ⚠ BREAKING CHANGES

* **redis:** the `count` input of redis.slowlog is `limit`, and the `slowlog.count` configuration key is `slowlog.limit`.

### Features

* **redis:** the slow log's row bound is `limit`, as every other row bound is ([cd17f3c](https://github.com/this-is-tobi/rta-plugins/commit/cd17f3c421b61757e488978a90c7dcb787fcb971))


### Bug Fixes

* **redis:** a certificate that does not verify is named for why, macOS's length rule for its fix ([d210a42](https://github.com/this-is-tobi/rta-plugins/commit/d210a42a3b8a1db504288e6e321f0c7ffb0c76a5))
* **redis:** a name that does not draw as itself is listed quoted, written out ([b337fda](https://github.com/this-is-tobi/rta-plugins/commit/b337fda52e4cfcc08f9958520c1445a0d5aca011))
* **redis:** a refusal the server gave names the profile, not the end of its forward ([c299019](https://github.com/this-is-tobi/rta-plugins/commit/c299019af9f1b526378344f09a328602fd1dc2b5))
* **redis:** a TLS refusal the server gave names the profile, not the end of its forward ([d20caef](https://github.com/this-is-tobi/rta-plugins/commit/d20caef00d4d68871c3d19b3dc87da3d1cc96a66))
* **redis:** a Valkey is named for what it is, and its mode is shown ([cc83747](https://github.com/this-is-tobi/rta-plugins/commit/cc837478090a8a24ff4d6b89e996ef3b0ff1de7e))
* **redis:** an ACL user without +ping is told the connection needs it ([7d2b28b](https://github.com/this-is-tobi/rta-plugins/commit/7d2b28b0fe6210908f171444012ca8f819984ba0))
* **redis:** redis.key.get and redis.config.get say what comes back masked, which is on every surface ([d9eeb07](https://github.com/this-is-tobi/rta-plugins/commit/d9eeb07f489f08d6ba57ba290e44fe35925a4202))
* **redis:** redis.key.get stops telling its reader to take `grant.allow` ([7f96dc2](https://github.com/this-is-tobi/rta-plugins/commit/7f96dc2d5da9764456f05aa257a383ba39d6218e))
* **redis:** the calls a message hands over reach the server it came from ([f6da1f5](https://github.com/this-is-tobi/rta-plugins/commit/f6da1f5c9861a2905d35df1c51883bc8eb8d7ef7))
* **redis:** the overview names the profile, not the end of its forward ([35421d8](https://github.com/this-is-tobi/rta-plugins/commit/35421d8f00c5d5dfaf3d5879cd32417ed135ef25))


### Code Refactoring

* **redis:** name the profile, its forward and a certificate's names with the SDK's helpers ([b00f074](https://github.com/this-is-tobi/rta-plugins/commit/b00f074d9a123cee1b8be795606d0f995c63e12f))
* **redis:** the forward's name refusal is the SDK's, not a copy kept by hand ([4008fe9](https://github.com/this-is-tobi/rta-plugins/commit/4008fe9464d9ddeeaf8c4945a63f272052239809))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.21...plugins/redis/v0.2.0) (2026-10-03)


### Features

* **redis:** the cluster view shows every node's offset and each replica's distance behind ([6df39a7](https://github.com/this-is-tobi/rta-plugins/commit/6df39a78aff6b7b78ef5ef6f12ca1d3c29bdd711))
* **redis:** the overview says how far behind each replica is and whether it can resume ([33e7e48](https://github.com/this-is-tobi/rta-plugins/commit/33e7e4814ddd82e5e7eb16b10898836d79447662))
* **redis:** tls-server-name checks a forwarded server's certificate for its own name ([0aa32c1](https://github.com/this-is-tobi/rta-plugins/commit/0aa32c1d325d91289966c60ca24e7ae30daad9e6))


### Bug Fixes

* **redis:** a certificate for another name is named as that, not as out of reach ([9dc30ae](https://github.com/this-is-tobi/rta-plugins/commit/9dc30ae8305b4d328fa2e387f98c45ebb98158da))
* **redis:** a certificate is answered with the CA to name by the SDK's reading of its issuer ([1ed032a](https://github.com/this-is-tobi/rta-plugins/commit/1ed032a75d520fcce714a49ba2c117fde96a5c3e))
* **redis:** a name refused through a forward is said to be the forward's, with what gets through ([1a0d255](https://github.com/this-is-tobi/rta-plugins/commit/1a0d2557dad1ecd019aee471aded09a13ab20d09))
* **redis:** a refusal on this machine is named as the port-forward that exited ([e7de3ef](https://github.com/this-is-tobi/rta-plugins/commit/e7de3ef8eb3ede4759a5ecece8dfbcbe5087d0f7))
* **redis:** a setting and its value are spelled by the SDK's naming on every surface ([9732411](https://github.com/this-is-tobi/rta-plugins/commit/9732411553170a1dd30100bcc5b67294969b9f2b))
* **redis:** a TLS server that hangs up through a forward is sent to ca-file, not to tls ([286be7d](https://github.com/this-is-tobi/rta-plugins/commit/286be7d53186e6eb50198651c2e6a9a3cdf21feb))
* **redis:** the listing a missing key offers reaches the server the lookup reached ([84624de](https://github.com/this-is-tobi/rta-plugins/commit/84624de29a7424aa3ffa6b671ce5baf6ff2142f1))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.1.21](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.20...plugins/redis/v0.1.21) (2026-09-29)


### Bug Fixes

* **redis:** a replication peer at an IPv6 address is named [::1]:6380, not ::1:6380 ([86f9e47](https://github.com/this-is-tobi/rta-plugins/commit/86f9e477d3dacdbe2847f94e5476ab7b4f94c820))
* **redis:** ca-file, cert-file and key-file resolve a leading ~, as the other paths do ([d72e5c8](https://github.com/this-is-tobi/rta-plugins/commit/d72e5c84d20d3496a22f769e1cd090847ec3ac1a))


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.1.20](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.19...plugins/redis/v0.1.20) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.1.19](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.18...plugins/redis/v0.1.19) (2026-09-28)


### Bug Fixes

* **redis:** a ca-file with no PEM certificate says what it must hold, not what it might have been ([1535751](https://github.com/this-is-tobi/rta-plugins/commit/1535751f13bb8e3307cf63b12cff7a02d5c9eed2))
* **redis:** a name DNS cannot resolve is named alone, without the port beside it ([57356e7](https://github.com/this-is-tobi/rta-plugins/commit/57356e773bd97c5aa0f0678f2dbb716b55bd584b))
* **redis:** a password or CA the server wants is named as the operator's setting, never passed ([fe22a12](https://github.com/this-is-tobi/rta-plugins/commit/fe22a126fb1decec7cec12201b063a9ad97a5263))


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.1.18](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.17...plugins/redis/v0.1.18) (2026-09-28)


### Bug Fixes

* **redis:** a message names capabilities and inputs the way its reader's surface gives them ([6615aac](https://github.com/this-is-tobi/rta-plugins/commit/6615aac96d7280426e20d37d4d525cfab9484b46))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.1.17](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.16...plugins/redis/v0.1.17) (2026-09-27)


### Bug Fixes

* **redis:** one field, hit, miss or SCAN element is counted in the singular ([d82f4cc](https://github.com/this-is-tobi/rta-plugins/commit/d82f4cc9cc9bf4be5add5a968fc20b387de69568))


### Code Refactoring

* **redis:** each byte count reaches format.Bytes as the integer it arrives as ([2d42fde](https://github.com/this-is-tobi/rta-plugins/commit/2d42fde7a695bfcfd6a14869bedc5d1faa2a509d))


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.1.16](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.15...plugins/redis/v0.1.16) (2026-09-26)


### Bug Fixes

* **redis:** a database past the default sixteen is the server's to refuse ([7c899bc](https://github.com/this-is-tobi/rta-plugins/commit/7c899bcf150f53e82b9141f5d94c44aca6ff6610))


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.1.15](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.14...plugins/redis/v0.1.15) (2026-09-22)


### Bug Fixes

* **redis:** a one-key tree said "1 keys" ([fedafd5](https://github.com/this-is-tobi/rta-plugins/commit/fedafd531d356299cfddc04819f1f3ae34a3976d))


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.1.14](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.13...plugins/redis/v0.1.14) (2026-09-21)


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.1.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.12...plugins/redis/v0.1.13) (2026-09-20)


### Bug Fixes

* **redis:** a TLS connection is dropped when the caller stops waiting ([28ab621](https://github.com/this-is-tobi/rta-plugins/commit/28ab6217f85348b2530482dd2ad0de18ba6f31d9))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.1.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.11...plugins/redis/v0.1.12) (2026-09-19)


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.1.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.10...plugins/redis/v0.1.11) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.1.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.9...plugins/redis/v0.1.10) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.1.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.8...plugins/redis/v0.1.9) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## [0.1.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.7...plugins/redis/v0.1.8) (2026-09-13)


### Dependencies

* every plugin builds against rta v0.18.0 ([bc1a072](https://github.com/this-is-tobi/rta-plugins/commit/bc1a0726f923dea40b71355ffabb5395eef9f827))

## [0.1.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.6...plugins/redis/v0.1.7) (2026-09-11)


### Dependencies

* every plugin builds against rta v0.17.0 ([0280b69](https://github.com/this-is-tobi/rta-plugins/commit/0280b699951f4b1c85a5c125f8c01789a65062a5))

## [0.1.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.5...plugins/redis/v0.1.6) (2026-09-09)


### Dependencies

* every plugin builds against rta v0.16.0 ([587bb90](https://github.com/this-is-tobi/rta-plugins/commit/587bb9059aa623bab8a88a9b5556f0c6f5320037))

## [0.1.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.4...plugins/redis/v0.1.5) (2026-09-08)


### Bug Fixes

* **redis:** mask collection members the same way a scalar value is ([893094b](https://github.com/this-is-tobi/rta-plugins/commit/893094b8c2f9d493908671e5696c27d212211150))


### Dependencies

* every plugin builds against rta v0.15.0 ([a8203b7](https://github.com/this-is-tobi/rta-plugins/commit/a8203b7c0377c3c9440dd1940a34d74679840270))

## [0.1.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.3...plugins/redis/v0.1.4) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.14.0 ([4165a34](https://github.com/this-is-tobi/rta-plugins/commit/4165a3402bcbcbb4065a292d74942ebaa96950b2))

## [0.1.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.2...plugins/redis/v0.1.3) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.13.0 ([5b90f0f](https://github.com/this-is-tobi/rta-plugins/commit/5b90f0fa7f7ab18769820df68d51cee0041fe3cd))

## [0.1.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.1...plugins/redis/v0.1.2) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.12.0 ([887d933](https://github.com/this-is-tobi/rta-plugins/commit/887d933329fad6206abdcd576ebe509915c46931))

## [0.1.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/redis/v0.1.0...plugins/redis/v0.1.1) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.11.0 ([e2a63c9](https://github.com/this-is-tobi/rta-plugins/commit/e2a63c9e32dfa8f8a969ea47ee77a8a5540af691))

## 0.1.0 (2026-09-05)


### Features

* **redis:** health, memory, persistence, replication, the keyspace and the slow log ([cfbb458](https://github.com/this-is-tobi/rta-plugins/commit/cfbb458273c94cd370a8987d43697a166a5628f7))


### Dependencies

* every plugin builds against rta v0.10.0 ([f3dd4b3](https://github.com/this-is-tobi/rta-plugins/commit/f3dd4b32fe9ac781906511658718d80329192f07))
