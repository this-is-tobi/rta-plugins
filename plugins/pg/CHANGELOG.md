# Changelog

## [0.28.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.27.3...plugins/pg/v0.28.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Bug Fixes

* a refused password is looked for where the call reads it ([94e3ba2](https://github.com/this-is-tobi/rta-plugins/commit/94e3ba2356ed2e6bb6b538f1cdb179d17208f374))
* **pg:** a call that is stopped stops its statement on the server ([8f92849](https://github.com/this-is-tobi/rta-plugins/commit/8f928490ed75c46ac9d7816cc064615d80e094df))
* **pg:** a dump or a restore that is stopped is stopped on the server ([776f6cf](https://github.com/this-is-tobi/rta-plugins/commit/776f6cf674c8866c5576c7045f93936d25e88113))
* **pg:** a result over its bound is refused without the rest of it ([7a9226e](https://github.com/this-is-tobi/rta-plugins/commit/7a9226efd0fa8464cedd7b3074b247321557be80))


### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.27.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.27.2...plugins/pg/v0.27.3) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.27.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.27.1...plugins/pg/v0.27.2) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.27.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.27.0...plugins/pg/v0.27.1) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.27.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.26.4...plugins/pg/v0.27.0) (2026-12-29)


### Features

* **pg:** name the prepared transaction nobody ended ([1dbbae7](https://github.com/this-is-tobi/rta-plugins/commit/1dbbae7d2261afe5374b6a993a5b64d3f073cc35))


### Bug Fixes

* **mysql:** give a view no rows, and a large double its exponent ([a205817](https://github.com/this-is-tobi/rta-plugins/commit/a205817c3e44d1929c4b617f5b7834fa3650bbee))
* **pg:** say the rows, sizes and keys that psql says ([e086bb4](https://github.com/this-is-tobi/rta-plugins/commit/e086bb492f535d5e99388a7ea08b5f4ba1f34978))

## [0.26.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.26.3...plugins/pg/v0.26.4) (2026-12-29)


### Bug Fixes

* **pg:** a cell with nothing in it is empty ([09b7650](https://github.com/this-is-tobi/rta-plugins/commit/09b7650facecab9daeefd52c1ea7c6f871240ec0))


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.26.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.26.2...plugins/pg/v0.26.3) (2026-12-29)


### Bug Fixes

* **pg:** a row reads as psql writes it, whatever its columns hold ([7e3e8d3](https://github.com/this-is-tobi/rta-plugins/commit/7e3e8d37313a97dd3a3e9095c0d232e5ce9c46a9))
* **pg:** ssl-home takes no file of the working directory ([fb5fe6e](https://github.com/this-is-tobi/rta-plugins/commit/fb5fe6e438ec1a208560cc12e5ffd491d10ef8fe))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.26.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.26.1...plugins/pg/v0.26.2) (2026-12-28)


### Code Refactoring

* **pg:** the Service reads what a server says of a client certificate ([0552ca4](https://github.com/this-is-tobi/rta-plugins/commit/0552ca48d243367686f52f216d5780f177b185af))


### Dependencies

* **deps:** update github.com/jackc/pgx/v5 to v5.14.1 ([54ce57c](https://github.com/this-is-tobi/rta-plugins/commit/54ce57ca2a75f3c11a8f1ad564c8d63bb8241e8b))
* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.26.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.26.0...plugins/pg/v0.26.1) (2026-12-27)


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.26.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.25.2...plugins/pg/v0.26.0) (2026-12-26)


### Features

* **pg:** a transaction that failed and was left open asks for a look ([ca470d4](https://github.com/this-is-tobi/rta-plugins/commit/ca470d46943652ec3e953e282f07cd4ba8201137))

## [0.25.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.25.1...plugins/pg/v0.25.2) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.25.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.25.0...plugins/pg/v0.25.1) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.25.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.24.1...plugins/pg/v0.25.0) (2026-12-25)


### Features

* **pg:** a list cut at its limit says so in a field ([91d0478](https://github.com/this-is-tobi/rta-plugins/commit/91d0478388908447b3277a0805d5d0fce671d10e))
* **pg:** cancel what a session runs, or end the session ([cfa0fef](https://github.com/this-is-tobi/rta-plugins/commit/cfa0fef9e223856fb5f511dc252e6a26fd179136))
* **pg:** x on a session opens the page of ending it at once ([38dca44](https://github.com/this-is-tobi/rta-plugins/commit/38dca44d70c2148b7ea9f302affd84863d0c9cf7))


### Bug Fixes

* **pg:** a query does not end a session in passing ([908c328](https://github.com/this-is-tobi/rta-plugins/commit/908c328ea8f106a87ddf2686c12e5bfb62ccbee4))
* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.24.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.24.0...plugins/pg/v0.24.1) (2026-12-24)


### Bug Fixes

* **pg:** a query is held to the statements that read ([3924468](https://github.com/this-is-tobi/rta-plugins/commit/392446864b72e3fc68fe468ddf0885429c539ad5))


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.24.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.23.0...plugins/pg/v0.24.0) (2026-12-24)


### ⚠ BREAKING CHANGES

* **pg:** `rta pg schema billing` now names a table. Write `rta pg schema --schema billing` for a whole schema. Without either it still describes public.

### Features

* **pg:** a statement can be piped to pg.query ([7f5b84a](https://github.com/this-is-tobi/rta-plugins/commit/7f5b84a08323a5c14d24ba8fad195eb8c329b14f))
* **pg:** enter on a table opens its columns, and a schema fence holds pg.schema ([0dec91a](https://github.com/this-is-tobi/rta-plugins/commit/0dec91a48e1a3f2a4b695ca4615c63d9240b1c3e))


### Bug Fixes

* **pg:** pg.query says what a read only transaction leaves to the role ([c94bf31](https://github.com/this-is-tobi/rta-plugins/commit/c94bf310d7451a7b387307a22f81f45357eb0c9b))
* **pg:** the name of a database is not read as a verdict on its restore ([9e3af4e](https://github.com/this-is-tobi/rta-plugins/commit/9e3af4eec9c875e6fd6328a722d363918d4bd30e))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.23.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.22.0...plugins/pg/v0.23.0) (2026-12-23)


### Features

* **pg:** a session left in a transaction, a lock waited for and a transaction open for hours warn ([3252de8](https://github.com/this-is-tobi/rta-plugins/commit/3252de85804b78d9f712aa3c0884655ad15f6602))
* **pg:** the description of a schema is drawn in the colours of SQL ([434bc3a](https://github.com/this-is-tobi/rta-plugins/commit/434bc3a245fadf4ade85642fec5863238be8bfd5))
* **pg:** the overview names what is wrong with replication and since when archiving fails ([40ced8b](https://github.com/this-is-tobi/rta-plugins/commit/40ced8bfbd434c36d28a1fbdeb46431c3980e68a))
* **pg:** the overview says how near transaction ID wraparound is, and in which database ([b84eb23](https://github.com/this-is-tobi/rta-plugins/commit/b84eb2327acb9a27e634f6889ef7b6b6c70dd0fc))
* **pg:** the overview's page lists the longest transactions of the server and what blocks each ([1878084](https://github.com/this-is-tobi/rta-plugins/commit/187808423797b8ab6a0d8f49a9abb55f4e735e17))
* **pg:** the overview's page opens with what its tile says, and a section that fails says so ([bfd0101](https://github.com/this-is-tobi/rta-plugins/commit/bfd01014ef97160f72cc306242f5dba92e3808f5))


### Bug Fixes

* **pg:** a database or a role is not coloured by the word its name begins with ([ce407eb](https://github.com/this-is-tobi/rta-plugins/commit/ce407eb078b55e29dd1ca638153fdca1d4b85f86))
* **pg:** pg.activity says it lists one database, and the oldest server read is not called maintained ([bc0eb22](https://github.com/this-is-tobi/rta-plugins/commit/bc0eb229ea70dee7b92742d4acdcee690e7d18de))
* **pg:** what an ordinary role is not shown is said on the overview and not graded ([8205240](https://github.com/this-is-tobi/rta-plugins/commit/8205240c26657498ce7ec604d66bf90d3ea07c73))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.22.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.21.1...plugins/pg/v0.22.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **pg:** four settings are renamed, as flags, as keys of the pg section and in a profile's set:, secrets: and only:. sslmode is tls, sslrootcert is ca-file, sslcert is cert-file and sslkey is key-file. Their values are written as before: the five modes, and system in ca-file for this machine's own CAs. tls-server-name, ssl-home and the password's RTA_PG_PASSWORD keep their names. A section or a profile that states an old name stops the plugin until it is changed, and the refusal names the new one. A profile that says

### Features

* **pg:** connect through the SDK's Service ([e29977d](https://github.com/this-is-tobi/rta-plugins/commit/e29977dd5c9ef3ac429d49334b6bb0e080bdf429))


### Bug Fixes

* **pg:** a dump and a restore use the TLS sslmode names, never Kerberos in its place ([90c88d3](https://github.com/this-is-tobi/rta-plugins/commit/90c88d340ffe4ae7c1124df3e40425c3e18ddea1))
* **pg:** a server that offers no TLS is said to offer none ([11aae45](https://github.com/this-is-tobi/rta-plugins/commit/11aae4500ea8f4621eb93d136f2f48276b24b2b7))
* **pg:** the createdb line a restore offers checks the server against this machine's CAs too ([87a5b77](https://github.com/this-is-tobi/rta-plugins/commit/87a5b77a8daa01bf27d93164b04d1ca9d98ad1ad))


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.21.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.21.0...plugins/pg/v0.21.1) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.21.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.20.1...plugins/pg/v0.21.0) (2026-12-22)


### Features

* **pg:** keep a session's user and query on a narrow terminal, and name a table by its name ([9f97bf3](https://github.com/this-is-tobi/rta-plugins/commit/9f97bf344d75e976dfd6de532d3b9de981252e50))


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.20.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.20.0...plugins/pg/v0.20.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.20.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.19.0...plugins/pg/v0.20.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.19.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.18.5...plugins/pg/v0.19.0) (2026-12-21)


### ⚠ BREAKING CHANGES

* **pg:** pg.table.rows' `columns` input is now `select`. A script or an agent that passed `--columns` or `"columns"` passes `--select` or `"select"`; nothing else about the capability changed.

### Features

* **pg:** name table rows' column list select ([b2ace29](https://github.com/this-is-tobi/rta-plugins/commit/b2ace2900e64aa1f8c276d8b6b555a8056d1c7a9))

## [0.18.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.18.4...plugins/pg/v0.18.5) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.18.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.18.3...plugins/pg/v0.18.4) (2026-12-20)


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.18.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.18.2...plugins/pg/v0.18.3) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.18.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.18.1...plugins/pg/v0.18.2) (2026-12-19)


### Bug Fixes

* **pg:** table, database, session and slot lists hand each name over as it is ([e72c5aa](https://github.com/this-is-tobi/rta-plugins/commit/e72c5aa7d9df10ba4643830887b9c24e81a5c93c))


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.18.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.18.0...plugins/pg/v0.18.1) (2026-12-18)


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.18.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.17.7...plugins/pg/v0.18.0) (2026-12-15)


### Features

* **pg:** the declaration names pg_dump, pg_restore and psql, which the dump and restore run ([da7c4f4](https://github.com/this-is-tobi/rta-plugins/commit/da7c4f43c92cb78403ca511902b4ec790a37a97d))


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.17.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.17.6...plugins/pg/v0.17.7) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.17.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.17.5...plugins/pg/v0.17.6) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.17.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.17.4...plugins/pg/v0.17.5) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.17.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.17.3...plugins/pg/v0.17.4) (2026-11-28)


### Dependencies

* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.17.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.17.2...plugins/pg/v0.17.3) (2026-11-16)


### Dependencies

* **deps:** update github.com/jackc/pgx/v5 to v5.13.0 ([cabf7b5](https://github.com/this-is-tobi/rta-plugins/commit/cabf7b5a7e3ff8edfdaff741449efc70cd66acf6))
* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.17.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.17.1...plugins/pg/v0.17.2) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.17.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.17.0...plugins/pg/v0.17.1) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.16.3...plugins/pg/v0.17.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* **pg:** plugins.pg.limit is table.list.limit, database.list.limit, activity.limit, schema.limit, query.limit or table.rows.limit.

### Features

* **pg:** each listing's limit is a key of its own, on rta v0.60.0 ([b0037b9](https://github.com/this-is-tobi/rta-plugins/commit/b0037b90859f4dd4ceebf2cf6de7d049f3c705b0))


### Bug Fixes

* a ca-file is said to replace this machine's trust store, as it does ([464d55f](https://github.com/this-is-tobi/rta-plugins/commit/464d55fd65c64e95a218f1d58a7ed83fa446e365))


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))

## [0.16.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.16.2...plugins/pg/v0.16.3) (2026-11-07)


### Dependencies

* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.16.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.16.1...plugins/pg/v0.16.2) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.16.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.16.0...plugins/pg/v0.16.1) (2026-11-02)


### Dependencies

* **deps:** update go modules ([022d2b6](https://github.com/this-is-tobi/rta-plugins/commit/022d2b6d251f9d9799d03f76607c73051a9a1381))
* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.15.1...plugins/pg/v0.16.0) (2026-11-01)


### Features

* **pg:** a result column has its type's kind, and a time its type's form ([1c99951](https://github.com/this-is-tobi/rta-plugins/commit/1c99951f1a07fd3b50a33ba023038fb097ec6061))


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.15.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.15.0...plugins/pg/v0.15.1) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.14.2...plugins/pg/v0.15.0) (2026-11-01)


### Features

* **pg:** a table's sizes, lags and session states carry their values ([e1955e4](https://github.com/this-is-tobi/rta-plugins/commit/e1955e45651e39a20c5eb3c4eb0fcc59121cee85))


### Code Refactoring

* **pg:** the attention table is sorted before it is filled ([6d3217e](https://github.com/this-is-tobi/rta-plugins/commit/6d3217e1dacf2dcad1b45b7ebfe2ad19f3f1f1a1))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.14.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.14.1...plugins/pg/v0.14.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.14.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.14.0...plugins/pg/v0.14.1) (2026-10-31)


### Bug Fixes

* a hint marks the placeholder it names, which rta 0.52 would otherwise quote ([68242e2](https://github.com/this-is-tobi/rta-plugins/commit/68242e26fb2e3c313fbbad64a907f4d86381dec6))


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.13.3...plugins/pg/v0.14.0) (2026-10-26)


### Features

* **pg:** a refusal of one input names it ([57936be](https://github.com/this-is-tobi/rta-plugins/commit/57936be6112d80681ac0274c8a9e0fc8170b2c20))


### Bug Fixes

* **pg,mariadb,mysql,qdrant:** a dump that cannot be looked at is not said to be missing ([84f303d](https://github.com/this-is-tobi/rta-plugins/commit/84f303d2bce03870f8f5de046e76603575bb69df))
* **pg:** a statement naming a database that is not there is the statement's failure ([cae224f](https://github.com/this-is-tobi/rta-plugins/commit/cae224fd7422a6df9123badf7c8030a87d09821f))
* **pg:** too many rows is answered by the limit alone, and names it ([adfc3a3](https://github.com/this-is-tobi/rta-plugins/commit/adfc3a3db0c8bb1b21bf9a9589444c288f5c2511))


### Code Refactoring

* the plugins read their path inputs with the SDK's plugin.PathInput ([02145de](https://github.com/this-is-tobi/rta-plugins/commit/02145de2e57deab7bc3ea2d22fa1f18796eeddcf))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.13.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.13.2...plugins/pg/v0.13.3) (2026-10-26)


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.13.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.13.1...plugins/pg/v0.13.2) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.13.0...plugins/pg/v0.13.1) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.12.0...plugins/pg/v0.13.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **pg:** a script or an agent that matches the code of a pg failure matches `pg.tls.client.auth.failed` where a certificate was presented and refused, and `pg.tls.client.required` only where none was; both used to be `pg.tls.client.required`. `pg.tls.client.role` is now `pg.tls.client.role.denied`. The messages and hints are the same. No README changes, since no declaration names any of these codes.

### Bug Fixes

* **pg:** a client certificate the server turns down ends in the family's endings ([219bf74](https://github.com/this-is-tobi/rta-plugins/commit/219bf742b4082277cd882e5190923e7fe0502716))


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.11.0...plugins/pg/v0.12.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **pg:** the overview's compact form leads with a verdict and the state of the server

### Features

* **pg:** the overview's compact form leads with a verdict and the state of the server ([c156585](https://github.com/this-is-tobi/rta-plugins/commit/c15658529df259b4eeab65f28bfcac17f442e11d))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.10.0...plugins/pg/v0.11.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **pg:** the code of a timeout is pg.timeout, as the other plugins spell it

### Bug Fixes

* **pg:** a schema fence narrows the largest tables of the overview detail ([ba9dd24](https://github.com/this-is-tobi/rta-plugins/commit/ba9dd2470c8fe80d18010ae08330703ca768bd2a))
* **pg:** the active queries of the overview leave out its own session ([3da9bb0](https://github.com/this-is-tobi/rta-plugins/commit/3da9bb007c4fc7dc732eaa5622cbd20e3f9692b9))
* **pg:** the code of a timeout is pg.timeout, as the other plugins spell it ([4c6d734](https://github.com/this-is-tobi/rta-plugins/commit/4c6d734f2c4024a62ddc8aef1f13f608e46d5fb5))


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.9.3...plugins/pg/v0.10.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **pg:** only the backup is called dump; schema, rows and replication are renamed

### Bug Fixes

* **pg:** an empty database, table or session listing says what it is ([8354b26](https://github.com/this-is-tobi/rta-plugins/commit/8354b26d65412614334f02ede8ba9e8f700ac19d))
* **pg:** only the backup is called dump; schema, rows and replication are renamed ([bc0512e](https://github.com/this-is-tobi/rta-plugins/commit/bc0512e30d135cbb63e26b60c8707f2e643fe5ef))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.9.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.9.2...plugins/pg/v0.9.3) (2026-10-17)


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.9.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.9.1...plugins/pg/v0.9.2) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.9.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.9.0...plugins/pg/v0.9.1) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.8.0...plugins/pg/v0.9.0) (2026-10-15)


### ⚠ BREAKING CHANGES

* **sql:** mysql and mariadb table and database listings take a limit of at most 1000, not 10000, and show 50 tables and 50 databases by default, not 200 and 100. A call above 1000 is refused, and a setting above it is held to it.

### Features

* **sql:** the table and database listings share one bound ([f8abfd1](https://github.com/this-is-tobi/rta-plugins/commit/f8abfd182525672e4e057fb30cfd281b27ee6319))


### Bug Fixes

* **pg:** a refused port here asks about the server before the forward ([2a12896](https://github.com/this-is-tobi/rta-plugins/commit/2a12896c7cdf0aaa09b7e2ffaf4cec684b8904df))
* **pg:** say what the size bound protects and what the bridge does to a big answer ([7e8c809](https://github.com/this-is-tobi/rta-plugins/commit/7e8c809a35564b3b8bca3e7feccec83ed5b531a2))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.7.3...plugins/pg/v0.8.0) (2026-10-14)


### Features

* **pg:** status and the overview say where the wal stands ([a0c45f8](https://github.com/this-is-tobi/rta-plugins/commit/a0c45f84c22cbb32389da61e1e9c7d191e22a3d4))


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.7.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.7.2...plugins/pg/v0.7.3) (2026-10-13)


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.7.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.7.1...plugins/pg/v0.7.2) (2026-10-12)


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.7.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.7.0...plugins/pg/v0.7.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.6.1...plugins/pg/v0.7.0) (2026-10-06)


### Features

* **pg:** an agent reads a short text for the four capabilities over its budget ([664ee85](https://github.com/this-is-tobi/rta-plugins/commit/664ee85a94aff101df5b79000033f9edd5d8e1ff))
* **pg:** search words, examples and the short flags psql and pg_dump already taught ([26bc8a6](https://github.com/this-is-tobi/rta-plugins/commit/26bc8a685dcc6e68a3f0c07388c711e09dff7694))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.6.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.6.0...plugins/pg/v0.6.1) (2026-10-05)


### Code Refactoring

* **pg:** libpq's directory and a client key's mode are read one way, with no Windows branch ([41d6ffa](https://github.com/this-is-tobi/rta-plugins/commit/41d6ffaf8d95d087b64853f89d633cc7277cf44a))


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.5.0...plugins/pg/v0.6.0) (2026-10-04)


### ⚠ BREAKING CHANGES

* **pg:** sslmode verify-ca or verify-full with ssl-home on is refused when ~/.postgresql/root.crl exists. Move the list aside, or drop ssl-home and name the files.
* **pg:** a client certificate, key or root certificate found under ~/.postgresql is no longer used, by the driver or by the children. Name them with sslcert, sslkey and sslrootcert, or set ssl-home to have rta search libpq's directory.

### Features

* **pg:** sslcert and sslkey name the client certificate, and nothing is read from ~/.postgresql ([6743f34](https://github.com/this-is-tobi/rta-plugins/commit/6743f34d9ea7c1ae4ab84b67b67ea86a7b3a9730))
* **pg:** tls-server-name names what the certificate is checked for, and turns TLS on in a forward ([b146fff](https://github.com/this-is-tobi/rta-plugins/commit/b146fff5724728163f665fbec8a3936964408aca))


### Bug Fixes

* **pg:** a certificate that does not verify is named for why, macOS's length rule for its fix ([bcab8a7](https://github.com/this-is-tobi/rta-plugins/commit/bcab8a7563d0aca6e4609ffa0b1ddacac3ab7a9c))
* **pg:** a column's type named by a stranger is written in SQL's own escape ([41504fe](https://github.com/this-is-tobi/rta-plugins/commit/41504fe788ccc9e1c36e7c3ea5977fddb119b36c))
* **pg:** a dump or a restore over TLS through a kube: forward is refused before it connects ([79e65d7](https://github.com/this-is-tobi/rta-plugins/commit/79e65d7746ddc8a0a80872c3d7fb28d5bec356be))
* **pg:** a name a stranger chose is shown written out when it does not read as itself ([f37de54](https://github.com/this-is-tobi/rta-plugins/commit/f37de54f3e5737e668e10c5383d0b48ee97553ee))
* **pg:** a refusal the server gave names the profile, not the end of its forward ([8288ca9](https://github.com/this-is-tobi/rta-plugins/commit/8288ca96e0c1e569f2be978269a65119b63a8fbb))
* **pg:** a restore and a schema description name the server as the reader reaches it again ([cca3b87](https://github.com/this-is-tobi/rta-plugins/commit/cca3b87efd08763a3c58e5b87f4cd4a3ba8e5058))
* **pg:** a root certificate ssl-home found is named as found, with the way to stop reading it ([cf3bb05](https://github.com/this-is-tobi/rta-plugins/commit/cf3bb05f5add9b97c8d5116ec4d3efb81cd62b93))
* **pg:** a slot given up on says why, and only the reasons about WAL talk about WAL ([26309fb](https://github.com/this-is-tobi/rta-plugins/commit/26309fb157407b70da5e0e7cba074fbffdd22dfd))
* **pg:** a TLS refusal the server gave names the profile, not the end of its forward ([6167c09](https://github.com/this-is-tobi/rta-plugins/commit/6167c098293bb9b0b86ce6e19874a0225f6ab2e7))
* **pg:** fewer synchronous standbys than synchronous_standby_names asks for is a stall ([f798afb](https://github.com/this-is-tobi/rta-plugins/commit/f798afb1cbd9412ad11c7694a7924c9ba9b0a803))
* **pg:** pg.table.list and pg.activity say when they stopped at their limit ([93cd9d9](https://github.com/this-is-tobi/rta-plugins/commit/93cd9d918540525da38ff769f160b4a165b92fd7))
* **pg:** pg.table.list refuses a schema that is not there, as pg.schema.dump does ([173f91b](https://github.com/this-is-tobi/rta-plugins/commit/173f91b1d4d425cdb327d2e5558733e2ae913fd7))
* **pg:** ssl-home beside a revocation list under ~/.postgresql is refused where TLS verifies ([83282af](https://github.com/this-is-tobi/rta-plugins/commit/83282affa4bb17bd12b377bd73686b88f27e9e6f))
* **pg:** the createdb line a missing restore target offers is one word per value to a shell ([89bfb08](https://github.com/this-is-tobi/rta-plugins/commit/89bfb08c6a6eed459d61b3319f0105b953e12ecf))
* **pg:** the descriptions an agent reads stop pointing at calls it cannot make ([f29b92d](https://github.com/this-is-tobi/rta-plugins/commit/f29b92d277cff46bef30eb68d38f507d2fb67efb))
* **pg:** the GRANT the hidden-standby hint offers quotes the role the way SQL does ([5810bbd](https://github.com/this-is-tobi/rta-plugins/commit/5810bbd6c218c54b7ee7d68011ee04d9a16206fd))
* **pg:** the GRANT the hidden-standby hint offers writes an odd role in SQL's own escape ([2d543ca](https://github.com/this-is-tobi/rta-plugins/commit/2d543cabc72ae687bbdc22614985083f0c566506))
* **pg:** the listings and status checks a refusal offers reach the server the refusal came from ([64131b9](https://github.com/this-is-tobi/rta-plugins/commit/64131b94919488293d4a83cebab5a684ab14e0bc))
* **pg:** the policy lookup a hint offers writes an odd table name in SQL's own escape ([0b2c7b2](https://github.com/this-is-tobi/rta-plugins/commit/0b2c7b29ed849f53bee9a6011b39c8324e7e1c6e))
* **pg:** the policy query a row-level-security refusal offers is for this table and quoted ([d66f781](https://github.com/this-is-tobi/rta-plugins/commit/d66f781454318183d515e57e0882be128699aa9f))
* **pg:** the schema description writes an odd name as SQL's own escape ([87941e6](https://github.com/this-is-tobi/rta-plugins/commit/87941e6fa9009151a1c3478acf75ee1eb1f1ca87))
* **pg:** through a forward, a refused certificate's hint stops naming the sslmode the host refuses ([879e7ec](https://github.com/this-is-tobi/rta-plugins/commit/879e7ecb45fc95acb4d94590206d2cb5356cce7c))


### Code Refactoring

* **pg:** name the profile and its forward, and what reaches the server, with the SDK's ([bced140](https://github.com/this-is-tobi/rta-plugins/commit/bced140af305a59bba0e158dddb8239a3e8bb02c))
* **pg:** the certificate-for-another-name refusal is the SDK's, with pg's own code ([06d4e1b](https://github.com/this-is-tobi/rta-plugins/commit/06d4e1b2d4d8290d4a5e0aa12b36a08cea04ca52))
* **pg:** the views read through a querier, so what they show is testable without a server ([38ca336](https://github.com/this-is-tobi/rta-plugins/commit/38ca33674976a6118abaf2c81cee31d2d41e625d))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.4.0...plugins/pg/v0.5.0) (2026-10-03)


### Features

* **pg:** pg.replication shows where every member is and how far behind it is ([fc82dfa](https://github.com/this-is-tobi/rta-plugins/commit/fc82dfad9a65bccfc4e2c9d0f1992fee064d1a6e))
* **pg:** the compact overview carries one line of replication ([27611be](https://github.com/this-is-tobi/rta-plugins/commit/27611be63d738310a6195ee1eca4830451a30f4a))


### Bug Fixes

* **pg:** a dump's restore line reaches the server again by its profile, not a closed forward ([bd844e7](https://github.com/this-is-tobi/rta-plugins/commit/bd844e709e429d22a3070d7b19c1caaeeb060932))
* **pg:** a server that takes a connection over TLS only is named as that, not as a bad password ([b2ac6c0](https://github.com/this-is-tobi/rta-plugins/commit/b2ac6c0fbedfcaeeb2e272224fb744ac563a5895))
* **pg:** a setting, an input and its value are spelled by the SDK's naming on every surface ([2a29f5e](https://github.com/this-is-tobi/rta-plugins/commit/2a29f5e7005ac7423c321813849c115223e9bedc))
* **pg:** only a certificate from an unknown issuer is answered with the CA to name ([ba092bc](https://github.com/this-is-tobi/rta-plugins/commit/ba092bc10b7786997026f42f1a7d16e39f216c5a))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.19...plugins/pg/v0.4.0) (2026-09-29)


### ⚠ BREAKING CHANGES

* **pg:** sslmode verify-ca with no sslrootcert is refused. Name the server's CA in sslrootcert, ~/.postgresql/root.crt when that is where it is, or set sslmode to verify-full to check against this machine's own CAs.
* **pg:** sslrootcert system beside sslmode prefer, require or verify-ca is refused. Set sslmode to verify-full, or name the server's CA as a file.
* **pg:** sslrootcert beside sslmode prefer or require is refused. Set sslmode to verify-ca, which is what require did with a CA, or to verify-full to check the server's name as well.

### Bug Fixes

* **pg:** a certificate macOS does not trust is answered with the CA, not "could not connect" ([5f5ebcc](https://github.com/this-is-tobi/rta-plugins/commit/5f5ebcc743edd305a87fa36bf90b3b6da8e11242))
* **pg:** a dump written by a pg_dump newer than its server says where it restores, and the fix ([96daad6](https://github.com/this-is-tobi/rta-plugins/commit/96daad648fddda3bcb5937b64b8c79b872fe04e0))
* **pg:** a restore into a server older than what wrote it is named as the skew, with the fix ([ae4fd53](https://github.com/this-is-tobi/rta-plugins/commit/ae4fd53b8b6edd79918110462414edff25090fb4))
* **pg:** a restore's missing database is created on the server it reached, port and role named ([3126901](https://github.com/this-is-tobi/rta-plugins/commit/3126901d62207664d036d09e4f7b2a992309d7c7))
* **pg:** an IPv6 server is named [::1]:5432 in messages and receipts, not ::1:5432 ([4e90cb5](https://github.com/this-is-tobi/rta-plugins/commit/4e90cb5b600eaeca369d9d7b89db6bed425cdfc0))
* **pg:** an sslrootcert that cannot be read or holds no certificate is named as that ([2ea70b4](https://github.com/this-is-tobi/rta-plugins/commit/2ea70b4f453548e3baa44e889b74ce6630586e3d))
* **pg:** pg_dump, psql and pg_restore connect within the plugin's bound, and its end is named ([6e97576](https://github.com/this-is-tobi/rta-plugins/commit/6e975769475dad7bbb0d2fde32454ab4f12b9c82))
* **pg:** rejected credentials name where the password is read from, never a variable to set ([b25a4b7](https://github.com/this-is-tobi/rta-plugins/commit/b25a4b7fdabc9ca769a3c22996b9362b1a5fe774))
* **pg:** sslrootcert beside prefer or require is refused, not left inert or implied ([4b94e4d](https://github.com/this-is-tobi/rta-plugins/commit/4b94e4dfe088d96b1ef19e347eb34115d477bf48))
* **pg:** sslrootcert resolves a leading ~ and is made absolute, as the other paths are ([abe43d7](https://github.com/this-is-tobi/rta-plugins/commit/abe43d72b1fc0d219f7ce329349d70ebd9e53779))
* **pg:** sslrootcert system is taken beside verify-full alone, as libpq takes it ([8585293](https://github.com/this-is-tobi/rta-plugins/commit/858529374e55878d1387bf33add5e1beedd04c11))
* **pg:** the connect is bounded, and a host no route reaches is not a port nothing listens on ([79adf2a](https://github.com/this-is-tobi/rta-plugins/commit/79adf2a46d57e31d17fa244e2a9833d832cbcedf))
* **pg:** verify-ca without sslrootcert is refused, not checked against the system store ([2e1ce15](https://github.com/this-is-tobi/rta-plugins/commit/2e1ce1584678470e9148647913307d663d55c4db))


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.3.19](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.18...plugins/pg/v0.3.19) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.3.18](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.17...plugins/pg/v0.3.18) (2026-09-28)


### Bug Fixes

* **pg:** an untrusted certificate names sslrootcert as the operator's setting, never as passed ([f2b535f](https://github.com/this-is-tobi/rta-plugins/commit/f2b535f08ac192b0171594de551d0f38243c55c6))
* **pg:** the dump receipt's restore line keeps the TLS the dump was taken over ([e949b8b](https://github.com/this-is-tobi/rta-plugins/commit/e949b8b6522ee01e51c0de24d12386d687252fba))


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.3.17](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.16...plugins/pg/v0.3.17) (2026-09-28)


### Bug Fixes

* **pg:** a flag of pg_dump or its clients is named with its program, never bare ([d7122ea](https://github.com/this-is-tobi/rta-plugins/commit/d7122eaa0917cd0252fcd6e1bbe71147c0a8c3e3))
* **pg:** a message names capabilities and inputs the way its reader's surface gives them ([023da97](https://github.com/this-is-tobi/rta-plugins/commit/023da979c92e276c8dcba3c76298c69f342f71ec))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.3.16](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.15...plugins/pg/v0.3.16) (2026-09-27)


### Bug Fixes

* **pg:** a limit of one row is refused as "more than 1 row" ([28a85fe](https://github.com/this-is-tobi/rta-plugins/commit/28a85fe4b82712ea5c95b6dbf0a3ecce488b460d))


### Code Refactoring

* **pg:** each byte count reaches format.Bytes as the integer it arrives as ([b8f17a5](https://github.com/this-is-tobi/rta-plugins/commit/b8f17a5b14384fbe0adf4400fbf1f426ed892189))


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.3.15](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.14...plugins/pg/v0.3.15) (2026-09-26)


### Code Refactoring

* **pg:** answer three findings, none of them a defect ([50643ac](https://github.com/this-is-tobi/rta-plugins/commit/50643acf5b44daf260a0558bc436cadb2e908699))
* **pg:** take the tilde rule from the SDK rather than keeping a copy ([d735ee1](https://github.com/this-is-tobi/rta-plugins/commit/d735ee148c7304203605d01a1ab08e34f044db3c))


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.3.14](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.13...plugins/pg/v0.3.14) (2026-09-22)


### Bug Fixes

* **pg:** a one-relation database said "1 relations" ([a389382](https://github.com/this-is-tobi/rta-plugins/commit/a3893822b5d3186fcad33ed8a123e7ae68451cfa))


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.3.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.12...plugins/pg/v0.3.13) (2026-09-21)


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.3.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.11...plugins/pg/v0.3.12) (2026-09-20)


### Bug Fixes

* **pg:** what this role cannot see into says so, instead of reading as zero and empty ([182094c](https://github.com/this-is-tobi/rta-plugins/commit/182094c9ee5e869d7f823f5e30eae62906e7ee92))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.3.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.10...plugins/pg/v0.3.11) (2026-09-19)


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.3.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.9...plugins/pg/v0.3.10) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.3.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.8...plugins/pg/v0.3.9) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.3.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.7...plugins/pg/v0.3.8) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## [0.3.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.6...plugins/pg/v0.3.7) (2026-09-13)


### Dependencies

* every plugin builds against rta v0.18.0 ([bc1a072](https://github.com/this-is-tobi/rta-plugins/commit/bc1a0726f923dea40b71355ffabb5395eef9f827))

## [0.3.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.5...plugins/pg/v0.3.6) (2026-09-11)


### Dependencies

* every plugin builds against rta v0.17.0 ([0280b69](https://github.com/this-is-tobi/rta-plugins/commit/0280b699951f4b1c85a5c125f8c01789a65062a5))

## [0.3.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.4...plugins/pg/v0.3.5) (2026-09-09)


### Dependencies

* every plugin builds against rta v0.16.0 ([587bb90](https://github.com/this-is-tobi/rta-plugins/commit/587bb9059aa623bab8a88a9b5556f0c6f5320037))

## [0.3.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.3...plugins/pg/v0.3.4) (2026-09-08)


### Dependencies

* every plugin builds against rta v0.15.0 ([a8203b7](https://github.com/this-is-tobi/rta-plugins/commit/a8203b7c0377c3c9440dd1940a34d74679840270))

## [0.3.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.2...plugins/pg/v0.3.3) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.14.0 ([4165a34](https://github.com/this-is-tobi/rta-plugins/commit/4165a3402bcbcbb4065a292d74942ebaa96950b2))

## [0.3.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.1...plugins/pg/v0.3.2) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.13.0 ([5b90f0f](https://github.com/this-is-tobi/rta-plugins/commit/5b90f0fa7f7ab18769820df68d51cee0041fe3cd))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.3.0...plugins/pg/v0.3.1) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.12.0 ([887d933](https://github.com/this-is-tobi/rta-plugins/commit/887d933329fad6206abdcd576ebe509915c46931))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.2.1...plugins/pg/v0.3.0) (2026-09-06)


### Features

* what moves a whole store, or mints an identity, is declared for the person at the terminal ([858d399](https://github.com/this-is-tobi/rta-plugins/commit/858d3998105b6799a534522daf3114bc0c80126d))


### Dependencies

* every plugin builds against rta v0.11.0 ([e2a63c9](https://github.com/this-is-tobi/rta-plugins/commit/e2a63c9e32dfa8f8a969ea47ee77a8a5540af691))

## [0.2.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.2.0...plugins/pg/v0.2.1) (2026-09-05)


### Dependencies

* every plugin builds against rta v0.10.0 ([f3dd4b3](https://github.com/this-is-tobi/rta-plugins/commit/f3dd4b32fe9ac781906511658718d80329192f07))
* every plugin builds against rta v0.9.0 ([55d5047](https://github.com/this-is-tobi/rta-plugins/commit/55d504748e26a08aa25bcb300d90a136fbab7395))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/pg/v0.1.0...plugins/pg/v0.2.0) (2026-09-05)


### Features

* every preference an operator would set once is a config key ([a9f77b0](https://github.com/this-is-tobi/rta-plugins/commit/a9f77b0cd0f77ed080809d576e9a09027a0913ec))


### Dependencies

* every plugin builds against rta at its own name ([cc611ce](https://github.com/this-is-tobi/rta-plugins/commit/cc611ce000918ec4309ee33cfc6e4ee8315c69cd))

## 0.1.0 (2026-09-04)


### Dependencies

* the plugins become modules of this repository, pinned to rta v0.6.0 ([0428e9d](https://github.com/this-is-tobi/rta-plugins/commit/0428e9d8fda18d74bc1e76ecf1ffb5d5469d853c))
