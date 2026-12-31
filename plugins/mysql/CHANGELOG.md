# Changelog

## [0.24.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.23.3...plugins/mysql/v0.24.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Bug Fixes

* a refused password is looked for where the call reads it ([94e3ba2](https://github.com/this-is-tobi/rta-plugins/commit/94e3ba2356ed2e6bb6b538f1cdb179d17208f374))
* **mysql:** a query that is stopped is stopped on the server ([3297b1f](https://github.com/this-is-tobi/rta-plugins/commit/3297b1f18549bc810ec24aacec3b7956870e5ecf))
* **mysql:** a result over its bound is refused without the rest of it ([c0f37de](https://github.com/this-is-tobi/rta-plugins/commit/c0f37ded8300796f89eea74b862b0ea7b7630c3e))


### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.23.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.23.2...plugins/mysql/v0.23.3) (2026-12-30)


### Bug Fixes

* **mysql:** the activity leaves out rta's own connection and the event scheduler ([d86c4b2](https://github.com/this-is-tobi/rta-plugins/commit/d86c4b23b8ec6460a91df10385e94028d38f9b66))


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.23.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.23.1...plugins/mysql/v0.23.2) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.23.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.23.0...plugins/mysql/v0.23.1) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.23.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.22.2...plugins/mysql/v0.23.0) (2026-12-29)


### Features

* **mysql:** describe a schema's tables, and count its views and sequences ([f490f43](https://github.com/this-is-tobi/rta-plugins/commit/f490f434e8f74b64982efb362c97a36820d48380))


### Bug Fixes

* **mysql:** give a view no rows, and a large double its exponent ([a205817](https://github.com/this-is-tobi/rta-plugins/commit/a205817c3e44d1929c4b617f5b7834fa3650bbee))

## [0.22.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.22.1...plugins/mysql/v0.22.2) (2026-12-29)


### Bug Fixes

* **mysql:** a cell with nothing in it is empty ([27a30a3](https://github.com/this-is-tobi/rta-plugins/commit/27a30a3fee64118f0c0f0936c1cac61287d9a0b5))


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.22.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.22.0...plugins/mysql/v0.22.1) (2026-12-29)


### Bug Fixes

* **mysql:** bytes are written in hexadecimal, and a time as the server holds it ([36d921c](https://github.com/this-is-tobi/rta-plugins/commit/36d921cc411fa9c4422c80203d8dff60bde10977))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.22.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.21.4...plugins/mysql/v0.22.0) (2026-12-28)


### Features

* **mysql:** a MariaDB cancel can be held to the statement that was read ([3bf203e](https://github.com/this-is-tobi/rta-plugins/commit/3bf203e3e8b075df99887c37d777ac8d68d5a348))


### Bug Fixes

* **mysql:** a MariaDB cancel that comes as the statement ends is said to be done ([952139f](https://github.com/this-is-tobi/rta-plugins/commit/952139f7c3be98f97a3abf5fb1bf6ff397203560))


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.21.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.21.3...plugins/mysql/v0.21.4) (2026-12-27)


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.21.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.21.2...plugins/mysql/v0.21.3) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.87.0 ([f236022](https://github.com/this-is-tobi/rta-plugins/commit/f2360227447e1a807f2dd056a682958a3e226d8a))

## [0.21.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.21.1...plugins/mysql/v0.21.2) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.21.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.21.0...plugins/mysql/v0.21.1) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.21.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.20.1...plugins/mysql/v0.21.0) (2026-12-25)


### Features

* **mysql:** cancel what a session runs, or end the session ([8a07b66](https://github.com/this-is-tobi/rta-plugins/commit/8a07b66e1fe615321d99d13adf41f209c7daac25))
* **mysql:** x on a session opens the page of ending it at once ([c662b95](https://github.com/this-is-tobi/rta-plugins/commit/c662b95ff2affd791d5a4d37f5fc21407016622f))


### Bug Fixes

* **mysql:** a list cut at its limit no longer claims to be whole ([2347a41](https://github.com/this-is-tobi/rta-plugins/commit/2347a417d6d1baed22602edcf2c16fc1b4ba5633))
* **mysql:** a session seen after it was told to stop is said to be there ([951056d](https://github.com/this-is-tobi/rta-plugins/commit/951056db86eaa2700add6491ee374ffbc9097bd5))
* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.20.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.20.0...plugins/mysql/v0.20.1) (2026-12-24)


### Bug Fixes

* **mysql:** a query that writes a file on the server is refused ([a4bc594](https://github.com/this-is-tobi/rta-plugins/commit/a4bc594afb7f620b28560bf8ca9ce3c775e4feb8))


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.20.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.19.0...plugins/mysql/v0.20.0) (2026-12-24)


### ⚠ BREAKING CHANGES

* **mysql:** `rta mysql schema --table orders` and its short form -t are gone. Write `rta mysql schema orders`.

### Features

* **mysql:** a statement can be piped to mysql.query ([a15b37b](https://github.com/this-is-tobi/rta-plugins/commit/a15b37bf26a271ee5ee654c9519f4b52fd8ff2eb))
* **mysql:** enter on a table opens its columns, and mysql.schema takes the table by its place ([1f2557b](https://github.com/this-is-tobi/rta-plugins/commit/1f2557b02482424955439caec97a32d8fd355c5b))


### Bug Fixes

* **mysql:** a query is held to the statements that read ([430f109](https://github.com/this-is-tobi/rta-plugins/commit/430f1099fb342fb78ea04af3cdc7de72e16b7ff3))
* **mysql:** the name of a database is not read as a verdict on its restore ([86dbf1b](https://github.com/this-is-tobi/rta-plugins/commit/86dbf1b3d04add43090636cea80547ef98dde0c9))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.19.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.18.0...plugins/mysql/v0.19.0) (2026-12-23)


### Features

* **mysql:** a row of the overview leads with what is wrong and is coloured for it ([80275a4](https://github.com/this-is-tobi/rta-plugins/commit/80275a4ca74c0c1cec3e44ce6e620eeb4e4904c0))
* **mysql:** a session idle with locks held, a row waited for and a transaction open for hours warn ([4a2aae6](https://github.com/this-is-tobi/rta-plugins/commit/4a2aae6452574a3cad1d2b40e7285cdeed3a07c4))
* **mysql:** the overview says how many connections were refused, and the most there were at once ([3261a91](https://github.com/this-is-tobi/rta-plugins/commit/3261a918b18ebc40d046817e02e7da52d8e369cf))
* **mysql:** the overview's page lists the session its summary warns of ([ee43ffc](https://github.com/this-is-tobi/rta-plugins/commit/ee43ffce78031aad5e83ff30bd448671cdb96352))
* **mysql:** the overview's page opens with what its tile says, and a section that fails says so ([7e7f14a](https://github.com/this-is-tobi/rta-plugins/commit/7e7f14a0d2a060626a77c1a286c8e8376b3a2cb8))


### Bug Fixes

* **mysql:** a server or a database is not coloured by the word its name begins with ([e7bc049](https://github.com/this-is-tobi/rta-plugins/commit/e7bc0497d5a21bb792533de23b21ed6858f97114))
* **mysql:** an idle server has no thread running ([7a66579](https://github.com/this-is-tobi/rta-plugins/commit/7a665794522a07d63e8ebc676d4440a0ae995f77))
* **mysql:** the status page does not count its own session as a thread running ([c1f4ba1](https://github.com/this-is-tobi/rta-plugins/commit/c1f4ba1fa27a488f22ec336fa405b6a46c7fadb6))
* **mysql:** what an ordinary account is not shown is said on the overview and not graded ([3afe230](https://github.com/this-is-tobi/rta-plugins/commit/3afe230eea4dfe87ad7ffdc950245b37a205f6ee))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.18.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.17.1...plugins/mysql/v0.18.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **mysql:** the values of tls have other names. Wherever one is written, in a config section, in a profile's set: or after --tls, write:

### Features

* **mysql:** connect through the SDK's Service ([27dce2e](https://github.com/this-is-tobi/rta-plugins/commit/27dce2ecfdd70d2e1d77fc7b31c0aeeef59652b4))


### Bug Fixes

* **mysql:** a MariaDB dump or restore asks for TLS under the default tls ([c9ff40f](https://github.com/this-is-tobi/rta-plugins/commit/c9ff40ff089350eecf09f0f30f5517c4b968a556))
* **mysql:** a server with no TLS behind a forward is not answered with tls ([a6d7abb](https://github.com/this-is-tobi/rta-plugins/commit/a6d7abbf9feddd29c6d382a25e02a801fae30100))


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.17.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.17.0...plugins/mysql/v0.17.1) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.16.1...plugins/mysql/v0.17.0) (2026-12-22)


### Features

* **mysql:** keep a session's id, user and statement on a narrow terminal ([4a4d084](https://github.com/this-is-tobi/rta-plugins/commit/4a4d08492e1fd24ed49f20e9a2f35ccfe98a194e))


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.16.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.16.0...plugins/mysql/v0.16.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.15.5...plugins/mysql/v0.16.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.15.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.15.4...plugins/mysql/v0.15.5) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.15.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.15.3...plugins/mysql/v0.15.4) (2026-12-20)


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.15.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.15.2...plugins/mysql/v0.15.3) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.15.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.15.1...plugins/mysql/v0.15.2) (2026-12-19)


### Bug Fixes

* **mysql:** database, table and session lists hand each name over as it is ([1c2f1d4](https://github.com/this-is-tobi/rta-plugins/commit/1c2f1d4f0530de96e13e8f79171f51a94a41a831))


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.15.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.15.0...plugins/mysql/v0.15.1) (2026-12-18)


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.14.7...plugins/mysql/v0.15.0) (2026-12-15)


### Features

* **mysql:** the declaration names the dump and restore clients, for mysql and mariadb alike ([ac4d6de](https://github.com/this-is-tobi/rta-plugins/commit/ac4d6debb010705e0fc68ef7e03d1ddd156f7259))


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.14.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.14.6...plugins/mysql/v0.14.7) (2026-12-15)


### Bug Fixes

* **mysql:** mark the verify-ca InsecureSkipVerify for gosec ([30dc375](https://github.com/this-is-tobi/rta-plugins/commit/30dc37569cbeb1623c0207a6d22c4ec615e77934))


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.14.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.14.5...plugins/mysql/v0.14.6) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.14.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.14.4...plugins/mysql/v0.14.5) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.14.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.14.3...plugins/mysql/v0.14.4) (2026-11-28)


### Dependencies

* **deps:** update go modules ([40a4ada](https://github.com/this-is-tobi/rta-plugins/commit/40a4adad65a728bc0b7d5255471ee781bffd13ff))
* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.14.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.14.2...plugins/mysql/v0.14.3) (2026-11-16)


### Dependencies

* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.14.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.14.1...plugins/mysql/v0.14.2) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.14.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.14.0...plugins/mysql/v0.14.1) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.13.5...plugins/mysql/v0.14.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* **mysql:** plugins.mysql.limit is database.list.limit, table.list.limit, schema.limit, query.limit or activity.limit.

### Features

* **mysql:** each listing's limit is a key of its own, on rta v0.60.0 ([b85358c](https://github.com/this-is-tobi/rta-plugins/commit/b85358c418ff14b87405a1c1139b9349d569f2b0))


### Bug Fixes

* a ca-file is said to replace this machine's trust store, as it does ([464d55f](https://github.com/this-is-tobi/rta-plugins/commit/464d55fd65c64e95a218f1d58a7ed83fa446e365))


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))

## [0.13.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.13.4...plugins/mysql/v0.13.5) (2026-11-07)


### Dependencies

* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.13.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.13.3...plugins/mysql/v0.13.4) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.13.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.13.2...plugins/mysql/v0.13.3) (2026-11-02)


### Dependencies

* **deps:** update go modules ([022d2b6](https://github.com/this-is-tobi/rta-plugins/commit/022d2b6d251f9d9799d03f76607c73051a9a1381))
* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.13.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.13.1...plugins/mysql/v0.13.2) (2026-11-01)


### Bug Fixes

* **mysql:** a DATE result is written as the day, and a DATETIME keeps its fraction ([fb786a0](https://github.com/this-is-tobi/rta-plugins/commit/fb786a0b8fda256cbb91731866e93c189f3ca3ef))


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.13.0...plugins/mysql/v0.13.1) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.12.3...plugins/mysql/v0.13.0) (2026-11-01)


### Features

* **mysql:** sizes, a session's time and a replica's lag and backlog carry their values ([13ea819](https://github.com/this-is-tobi/rta-plugins/commit/13ea8194587a2e761ff099795365eaf0c22d36ea))


### Bug Fixes

* **mysql:** an UNSIGNED MEDIUMINT result column is a number ([2dbec41](https://github.com/this-is-tobi/rta-plugins/commit/2dbec41d3b5f1e678bb1570841981f9c7d31a989))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.12.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.12.2...plugins/mysql/v0.12.3) (2026-11-01)


### Code Refactoring

* **mysql:** the family package serves MySQL and MariaDB, each through its Engine ([4e8a529](https://github.com/this-is-tobi/rta-plugins/commit/4e8a52916a52309657f17fc083ca05d168252f18))
* **mysql:** the plugin's code moves into a family package, unchanged ([923beda](https://github.com/this-is-tobi/rta-plugins/commit/923beda9b102872dd5ac56ee54ce53d7ab428174))

## [0.12.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.12.1...plugins/mysql/v0.12.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.12.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.12.0...plugins/mysql/v0.12.1) (2026-10-31)


### Bug Fixes

* a hint marks the placeholder it names, which rta 0.52 would otherwise quote ([68242e2](https://github.com/this-is-tobi/rta-plugins/commit/68242e26fb2e3c313fbbad64a907f4d86381dec6))


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.11.4...plugins/mysql/v0.12.0) (2026-10-26)


### Features

* **mysql:** a refusal of one input names it ([845b8e6](https://github.com/this-is-tobi/rta-plugins/commit/845b8e60dd006b511c8db982a1d36e556718bd3c))


### Bug Fixes

* **mariadb,mysql:** a statement's refusal says what the server refused ([dc6537d](https://github.com/this-is-tobi/rta-plugins/commit/dc6537d01702a63abef2d57b612e21d1d2c28f20))
* **pg,mariadb,mysql,qdrant:** a dump that cannot be looked at is not said to be missing ([84f303d](https://github.com/this-is-tobi/rta-plugins/commit/84f303d2bce03870f8f5de046e76603575bb69df))


### Code Refactoring

* the plugins read their path inputs with the SDK's plugin.PathInput ([02145de](https://github.com/this-is-tobi/rta-plugins/commit/02145de2e57deab7bc3ea2d22fa1f18796eeddcf))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.11.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.11.3...plugins/mysql/v0.11.4) (2026-10-26)


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.11.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.11.2...plugins/mysql/v0.11.3) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.11.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.11.1...plugins/mysql/v0.11.2) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.11.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.11.0...plugins/mysql/v0.11.1) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.10.0...plugins/mysql/v0.11.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **mysql:** the overview's compact form leads with a verdict, and replication is in the tile

### Features

* **mysql:** the overview's compact form leads with a verdict, and replication is in the tile ([b3993d4](https://github.com/this-is-tobi/rta-plugins/commit/b3993d47ae5ef67da369007ca4c94fce3cf24656))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.9.0...plugins/mysql/v0.10.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **mysql:** the code of a timeout is mysql.timeout, as the other plugins spell it

### Bug Fixes

* **mysql:** the code of a timeout is mysql.timeout, as the other plugins spell it ([264deaa](https://github.com/this-is-tobi/rta-plugins/commit/264deaa19e873aca99899098460abc79057176c3))


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.8.3...plugins/mysql/v0.9.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **mariadb:** the schema is a flag with a config key, so a profile can fence it
* **mysql:** the schema is a flag with a config key, so a profile can fence it

### Bug Fixes

* **mariadb:** the schema is a flag with a config key, so a profile can fence it ([ce33b1e](https://github.com/this-is-tobi/rta-plugins/commit/ce33b1ec7f04d0ced150274b801a572f2fd3b99b))
* **mysql:** an empty database, table or session listing says what it is ([78a0267](https://github.com/this-is-tobi/rta-plugins/commit/78a026743842df26f363f0b2eacc50ee243d822f))
* **mysql:** the schema is a flag with a config key, so a profile can fence it ([7845018](https://github.com/this-is-tobi/rta-plugins/commit/7845018670112d4ba0fc75843f63325d04540e66))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.8.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.8.2...plugins/mysql/v0.8.3) (2026-10-17)


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.8.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.8.1...plugins/mysql/v0.8.2) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.8.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.8.0...plugins/mysql/v0.8.1) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.7.4...plugins/mysql/v0.8.0) (2026-10-15)


### ⚠ BREAKING CHANGES

* **sql:** mysql and mariadb table and database listings take a limit of at most 1000, not 10000, and show 50 tables and 50 databases by default, not 200 and 100. A call above 1000 is refused, and a setting above it is held to it.

### Features

* **sql:** the table and database listings share one bound ([f8abfd1](https://github.com/this-is-tobi/rta-plugins/commit/f8abfd182525672e4e057fb30cfd281b27ee6319))


### Bug Fixes

* **sql:** a refused connection says which port the server serves on ([f20749f](https://github.com/this-is-tobi/rta-plugins/commit/f20749f15a1836ce215980d78ec92a5a75b0ceb7))
* **sql:** mysql and mariadb take the query limit pg does ([4dfce18](https://github.com/this-is-tobi/rta-plugins/commit/4dfce18fb7dfcf3c41b35735ee5747018a5edda3))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.7.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.7.3...plugins/mysql/v0.7.4) (2026-10-14)


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.7.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.7.2...plugins/mysql/v0.7.3) (2026-10-13)


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.7.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.7.1...plugins/mysql/v0.7.2) (2026-10-12)


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.7.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.7.0...plugins/mysql/v0.7.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.6.1...plugins/mysql/v0.7.0) (2026-10-06)


### Features

* **mysql:** an agent reads a short text for query and replication.status, and so does mariadb ([e5b7f6c](https://github.com/this-is-tobi/rta-plugins/commit/e5b7f6c4b44bb09a579a149107d819a356ee6900))
* **mysql:** search words, examples and the short flags the mysql client already taught ([2aa1be8](https://github.com/this-is-tobi/rta-plugins/commit/2aa1be8dde8c1cf32f8c0fa15533fec12856deba))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.6.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.6.0...plugins/mysql/v0.6.1) (2026-10-05)


### Code Refactoring

* **mysql,mariadb:** the client's errno is this platform's own, with no Windows skip in tests ([4f772d3](https://github.com/this-is-tobi/rta-plugins/commit/4f772d36550ef30d017172468bbdc19e99a1f08b))


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.5.0...plugins/mysql/v0.6.0) (2026-10-04)


### Features

* **mysql:** a CA or a name to check reaches a server that insists on TLS through a forward ([b649396](https://github.com/this-is-tobi/rta-plugins/commit/b649396deed253ec04bcb81a299ea10735057309))


### Bug Fixes

* **mysql:** a certificate that does not verify is named for why, macOS's length rule for its fix ([bb73eaf](https://github.com/this-is-tobi/rta-plugins/commit/bb73eaf860c0073c112ae056f5d713695725961c))
* **mysql:** a certificate the server presented and nothing accepts names the profile ([6695be7](https://github.com/this-is-tobi/rta-plugins/commit/6695be7779b4f1e064d59d1ee6f032b55ba3f969))
* **mysql:** a listed name that does not draw as itself is shown quoted, not cleaned ([d78e7f7](https://github.com/this-is-tobi/rta-plugins/commit/d78e7f74c947296fc67854347c4767513cbbd67d))
* **mysql:** a long statement in the activity listing is cut between characters, not through one ([64496ff](https://github.com/this-is-tobi/rta-plugins/commit/64496ffc23bef632e941e5fc333706fb901726ae))
* **mysql:** a nameless certificate the system refuses for its length is not sent to verify-ca ([115da6e](https://github.com/this-is-tobi/rta-plugins/commit/115da6e6fd00a6beaf528f7bd6e6eec797ad9428))
* **mysql:** a refusal the server gave names the profile, not the end of its forward ([9b11369](https://github.com/this-is-tobi/rta-plugins/commit/9b11369beaa0210a5178b0304751f2b240362aa4))
* **mysql:** a rejected statement is not blamed on the connection; no database says what to do ([52d6eb7](https://github.com/this-is-tobi/rta-plugins/commit/52d6eb7a0dac476bf0f6bea9ec7d5541914dae79))
* **mysql:** a restore names the server as the reader reaches it again, not a forward's end ([d738bcc](https://github.com/this-is-tobi/rta-plugins/commit/d738bcc7ceb373878936d772f4de70097718dcca))
* **mysql:** a revoked certificate that names no host keeps the system's verdict, not verify-ca ([28156aa](https://github.com/this-is-tobi/rta-plugins/commit/28156aa7ea463ab7ee1550beb224e5b353f4c8a1))
* **mysql:** a schema-wide grant on a name with an underscore is not called narrow ([48bbac9](https://github.com/this-is-tobi/rta-plugins/commit/48bbac9c043fa2395687590b25a53fafc9ecb8dc))
* **mysql:** a session's time and the server's uptime read "1h", not "1h0m0s" ([2cdeeb9](https://github.com/this-is-tobi/rta-plugins/commit/2cdeeb97975acff2e55fdbd9da0de64cd86cc57f))
* **mysql:** mysql.query stops telling its reader to take `grant.allow` ([5d5189b](https://github.com/this-is-tobi/rta-plugins/commit/5d5189b77c2af3af73c526044538acdfebbff15d))
* **mysql:** the CREATE DATABASE a missing restore target offers quotes a name that needs it ([dcdfda2](https://github.com/this-is-tobi/rta-plugins/commit/dcdfda2963fd852c0171a815ed1ac236ac057d7a))
* **mysql:** the database, table and session listings say when they stopped at their limit ([9000a95](https://github.com/this-is-tobi/rta-plugins/commit/9000a952d3bc3d9a1c832d71559874fdead87a7d))
* **mysql:** the listings and status checks a refusal offers reach the server the refusal came from ([264f89e](https://github.com/this-is-tobi/rta-plugins/commit/264f89ec93fdcbaff79ae8ad445f8f1c3ffcfae2))
* **mysql:** the status page names the profile, not the end of its forward ([d47e4f4](https://github.com/this-is-tobi/rta-plugins/commit/d47e4f458b4406d6350715ce95f0f699361be0dd))


### Code Refactoring

* **mysql:** name the profile, its forward and a certificate's names with the SDK's helpers ([ef6ed52](https://github.com/this-is-tobi/rta-plugins/commit/ef6ed52bf919e82fd2c5d88d37f1d59a1c4374c2))
* **mysql:** the refusal for a certificate checked for a forward's end is the SDK's ([cd4785f](https://github.com/this-is-tobi/rta-plugins/commit/cd4785fdbc402058dcd2fd9deff406ce7a8f1884))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.4.0...plugins/mysql/v0.5.0) (2026-10-03)


### Features

* **mysql:** replication.status reads group replication membership and the majority ([ab8a10e](https://github.com/this-is-tobi/rta-plugins/commit/ab8a10eabc001d0fccb11e6b2e5e4b2c18d6ce69))
* **mysql:** replication.status shows role, lag, positions and replicas in one view ([732026a](https://github.com/this-is-tobi/rta-plugins/commit/732026a0b73d25ac3048c74e3729d9e3badd90b9))


### Bug Fixes

* **mysql:** a client that found no route to the server is named as that, not as refused ([266f969](https://github.com/this-is-tobi/rta-plugins/commit/266f969a47a751cec09f8bb892788ad5fed1f34f))
* **mysql:** a dump's restore line reaches the server again by its profile, not a closed forward ([338737c](https://github.com/this-is-tobi/rta-plugins/commit/338737c9c608adb63ae86045154a180ea35693d7))
* **mysql:** a server that insists on TLS through a forward is not sent to tls, which opens none ([fadb0c2](https://github.com/this-is-tobi/rta-plugins/commit/fadb0c2b51146a5b7153207df9d55f2456ad682d))
* **mysql:** a setting, an input and its value are spelled by the SDK's naming on every surface ([bb247c0](https://github.com/this-is-tobi/rta-plugins/commit/bb247c0c63f95994b0a8c93102d6d73ffc733bed))
* **mysql:** only a certificate from an unknown issuer is answered with the CA to name ([9da93ac](https://github.com/this-is-tobi/rta-plugins/commit/9da93ac0167759c30968bb2f58d0679227182a84))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.19...plugins/mysql/v0.4.0) (2026-09-29)


### Features

* **mysql:** a server behind a private CA is verified against ca-file, rather than not at all ([ed5536e](https://github.com/this-is-tobi/rta-plugins/commit/ed5536e45426ef5fcb3a1a6345a6eae39587bef3))
* **mysql:** tls verify-ca checks the server's chain against ca-file and not its name ([8e518e1](https://github.com/this-is-tobi/rta-plugins/commit/8e518e1a6d92583714663297184361e81df14605))


### Bug Fixes

* **mysql:** a certificate for another host, or for none, is named as that, not as out of reach ([40d6da8](https://github.com/this-is-tobi/rta-plugins/commit/40d6da8716d7f4ea741609ab4356b355768abae8))
* **mysql:** a dump or restore over tls true with no CA names ca-file as what the client needs ([dd9f8a4](https://github.com/this-is-tobi/rta-plugins/commit/dd9f8a4e56d22ebb1ba0e2f20f520f00e61c18a2))
* **mysql:** a dump or restore reaches the server its pre-flight checked, over TCP, not a socket ([c0a28df](https://github.com/this-is-tobi/rta-plugins/commit/c0a28dfc0293cb4e8f6c670359be6fa552701506))
* **mysql:** a restore names an IPv6 server [::1]:3306, not ::1:3306 ([36c9a1e](https://github.com/this-is-tobi/rta-plugins/commit/36c9a1e4b6bbde25b03c3791fe793cb66f0d037f))
* **mysql:** a server that insists on TLS, or offers none, is named as that, not as a failed query ([a8ab306](https://github.com/this-is-tobi/rta-plugins/commit/a8ab3064472188b0a3535c4c5d9a2f5bc6bdd7be))
* **mysql:** an IPv6 host is dialled as the address it is, not looked up as a name ([7357bb8](https://github.com/this-is-tobi/rta-plugins/commit/7357bb8bb2df8bbf44e4d1498d84177fd783e147))
* **mysql:** rejected credentials name where the password is read from, never a variable to set ([efea969](https://github.com/this-is-tobi/rta-plugins/commit/efea96962f65ceca901dca803eaf578f109c3eab))
* **mysql:** the restore's client connects within the plugin's bound, and a timeout is named ([c738ae8](https://github.com/this-is-tobi/rta-plugins/commit/c738ae84ca12c53987a2bd0e909c90944b89e1bd))


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.3.19](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.18...plugins/mysql/v0.3.19) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.3.18](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.17...plugins/mysql/v0.3.18) (2026-09-28)


### Bug Fixes

* **mysql:** the dump receipt's restore line keeps the TLS the dump was taken over ([49bb8fa](https://github.com/this-is-tobi/rta-plugins/commit/49bb8fa3dd71c8029554561019033d8b6381e26e))


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.3.17](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.16...plugins/mysql/v0.3.17) (2026-09-28)


### Bug Fixes

* **mysql:** a flag of mysqldump, the client or the server is named with its program, never bare ([0d068b2](https://github.com/this-is-tobi/rta-plugins/commit/0d068b236e354d0213ebff09c35aa33c9595bcd9))
* **mysql:** a message names capabilities and inputs the way its reader's surface gives them ([e926105](https://github.com/this-is-tobi/rta-plugins/commit/e9261054cf03793f4dbc9ee5f446951ba1270291))
* **mysql:** a name DNS cannot resolve is reported as that, not as nothing listening ([4ff50c9](https://github.com/this-is-tobi/rta-plugins/commit/4ff50c96d7f96bb9142b5bc94b6110b60e0b3df2))
* **mysql:** the query's description says it needs a grant, as every write now does ([19d4099](https://github.com/this-is-tobi/rta-plugins/commit/19d4099c3c583840554fdcfa9046290255991d2d))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.3.16](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.15...plugins/mysql/v0.3.16) (2026-09-27)


### Bug Fixes

* **mysql:** a dump receipt counts one table read live as "1 non-transactional table was" ([dfa3400](https://github.com/this-is-tobi/rta-plugins/commit/dfa3400d5914fdf0076668d91c4a59e55cd998d9))
* **mysql:** a limit that leaves one table or row out counts it in the singular ([5329c68](https://github.com/this-is-tobi/rta-plugins/commit/5329c68b7ce3388c90db509a4cbc7f7cfc724963))


### Code Refactoring

* **mysql:** each byte count reaches format.Bytes as the integer it arrives as ([1b8fdb0](https://github.com/this-is-tobi/rta-plugins/commit/1b8fdb0503fa35da82fe593be85bf1bd4a6bfa75))


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.3.15](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.14...plugins/mysql/v0.3.15) (2026-09-26)


### Code Refactoring

* **mysql:** take the tilde rule from the SDK rather than keeping a copy ([f49a619](https://github.com/this-is-tobi/rta-plugins/commit/f49a6199a04ec3f6b3d0e928de3bd4a94c9b8174))


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.3.14](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.13...plugins/mysql/v0.3.14) (2026-09-22)


### Bug Fixes

* **mysql:** a one-table schema said "1 tables" ([a49e505](https://github.com/this-is-tobi/rta-plugins/commit/a49e50505f030c1700904cb165c9d3e9029001b2))


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.3.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.12...plugins/mysql/v0.3.13) (2026-09-21)


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.3.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.11...plugins/mysql/v0.3.12) (2026-09-20)


### Bug Fixes

* **mysql:** what the grants hide is said, instead of passing for the whole ([fd9046f](https://github.com/this-is-tobi/rta-plugins/commit/fd9046f6ab151b7b46e5a9193c8725c3f303498e))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.3.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.10...plugins/mysql/v0.3.11) (2026-09-19)


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.3.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.9...plugins/mysql/v0.3.10) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.3.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.8...plugins/mysql/v0.3.9) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.3.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.7...plugins/mysql/v0.3.8) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## [0.3.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.6...plugins/mysql/v0.3.7) (2026-09-13)


### Dependencies

* every plugin builds against rta v0.18.0 ([bc1a072](https://github.com/this-is-tobi/rta-plugins/commit/bc1a0726f923dea40b71355ffabb5395eef9f827))

## [0.3.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.5...plugins/mysql/v0.3.6) (2026-09-11)


### Dependencies

* every plugin builds against rta v0.17.0 ([0280b69](https://github.com/this-is-tobi/rta-plugins/commit/0280b699951f4b1c85a5c125f8c01789a65062a5))

## [0.3.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.4...plugins/mysql/v0.3.5) (2026-09-09)


### Dependencies

* every plugin builds against rta v0.16.0 ([587bb90](https://github.com/this-is-tobi/rta-plugins/commit/587bb9059aa623bab8a88a9b5556f0c6f5320037))

## [0.3.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.3...plugins/mysql/v0.3.4) (2026-09-08)


### Dependencies

* every plugin builds against rta v0.15.0 ([a8203b7](https://github.com/this-is-tobi/rta-plugins/commit/a8203b7c0377c3c9440dd1940a34d74679840270))

## [0.3.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.2...plugins/mysql/v0.3.3) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.14.0 ([4165a34](https://github.com/this-is-tobi/rta-plugins/commit/4165a3402bcbcbb4065a292d74942ebaa96950b2))

## [0.3.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.1...plugins/mysql/v0.3.2) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.13.0 ([5b90f0f](https://github.com/this-is-tobi/rta-plugins/commit/5b90f0fa7f7ab18769820df68d51cee0041fe3cd))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.3.0...plugins/mysql/v0.3.1) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.12.0 ([887d933](https://github.com/this-is-tobi/rta-plugins/commit/887d933329fad6206abdcd576ebe509915c46931))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.2.1...plugins/mysql/v0.3.0) (2026-09-06)


### Features

* what moves a whole store, or mints an identity, is declared for the person at the terminal ([858d399](https://github.com/this-is-tobi/rta-plugins/commit/858d3998105b6799a534522daf3114bc0c80126d))


### Dependencies

* every plugin builds against rta v0.11.0 ([e2a63c9](https://github.com/this-is-tobi/rta-plugins/commit/e2a63c9e32dfa8f8a969ea47ee77a8a5540af691))

## [0.2.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.2.0...plugins/mysql/v0.2.1) (2026-09-05)


### Dependencies

* every plugin builds against rta v0.10.0 ([f3dd4b3](https://github.com/this-is-tobi/rta-plugins/commit/f3dd4b32fe9ac781906511658718d80329192f07))
* every plugin builds against rta v0.9.0 ([55d5047](https://github.com/this-is-tobi/rta-plugins/commit/55d504748e26a08aa25bcb300d90a136fbab7395))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/mysql/v0.1.0...plugins/mysql/v0.2.0) (2026-09-05)


### Features

* every preference an operator would set once is a config key ([a9f77b0](https://github.com/this-is-tobi/rta-plugins/commit/a9f77b0cd0f77ed080809d576e9a09027a0913ec))


### Dependencies

* every plugin builds against rta at its own name ([cc611ce](https://github.com/this-is-tobi/rta-plugins/commit/cc611ce000918ec4309ee33cfc6e4ee8315c69cd))

## 0.1.0 (2026-09-04)


### Dependencies

* the plugins become modules of this repository, pinned to rta v0.6.0 ([0428e9d](https://github.com/this-is-tobi/rta-plugins/commit/0428e9d8fda18d74bc1e76ecf1ffb5d5469d853c))
