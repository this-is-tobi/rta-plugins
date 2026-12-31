# Changelog

## [0.19.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.11...plugins/vault/v0.19.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.18.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.10...plugins/vault/v0.18.11) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.18.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.9...plugins/vault/v0.18.10) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.18.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.8...plugins/vault/v0.18.9) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.18.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.7...plugins/vault/v0.18.8) (2026-12-29)


### Bug Fixes

* **vault:** say which versions are gone, and refuse a KV v1 mount ([66cf34d](https://github.com/this-is-tobi/rta-plugins/commit/66cf34dfbb80f52b276a3136e64af35c7b699e00))

## [0.18.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.6...plugins/vault/v0.18.7) (2026-12-29)


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.18.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.5...plugins/vault/v0.18.6) (2026-12-29)


### Bug Fixes

* **vault:** a path, key, policy or mount that asks for another place is refused ([9e90bc8](https://github.com/this-is-tobi/rta-plugins/commit/9e90bc85a19164dc307cd86d9da4dcd281caa3c9))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.18.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.4...plugins/vault/v0.18.5) (2026-12-28)


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.18.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.3...plugins/vault/v0.18.4) (2026-12-27)


### Bug Fixes

* **vault:** the versions of a secret say how they stand ([76ec3bf](https://github.com/this-is-tobi/rta-plugins/commit/76ec3bf949ddd3f130ba44804adba9a7571eceef))


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.18.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.2...plugins/vault/v0.18.3) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.87.0 ([f236022](https://github.com/this-is-tobi/rta-plugins/commit/f2360227447e1a807f2dd056a682958a3e226d8a))

## [0.18.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.1...plugins/vault/v0.18.2) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.18.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.18.0...plugins/vault/v0.18.1) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.18.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.17.1...plugins/vault/v0.18.0) (2026-12-25)


### ⚠ BREAKING CHANGES

* **vault:** the ttl of vault.wrap.set needs a unit, on the command line and as `wrap.set.ttl` in a configuration. Vault read 300 as seconds: write 300s or 5m.

### Features

* **vault:** a version is brought back without leaving the versions ([d0250b8](https://github.com/this-is-tobi/rta-plugins/commit/d0250b8357c5fee0c3c21fd59e4f15957abdf600))
* **vault:** the ttl of a wrapped secret is read as a duration before anything is sent ([6115097](https://github.com/this-is-tobi/rta-plugins/commit/611509782381ae76e45bd780502593ca836a43ac))


### Bug Fixes

* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))
* **vault:** a version that is not a number is answered with the call that lists them ([55f6cb2](https://github.com/this-is-tobi/rta-plugins/commit/55f6cb2b826525422a4b479ccde1b256c7a2bcfc))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.17.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.17.0...plugins/vault/v0.17.1) (2026-12-24)


### Code Refactoring

* **vault:** why a standby node redirects is declared ([e015d20](https://github.com/this-is-tobi/rta-plugins/commit/e015d20c1d5f9174451179b8aacf4df65dca5664))


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.16.0...plugins/vault/v0.17.0) (2026-12-24)


### Features

* **vault:** a plaintext, a ciphertext and a wrapping token can be piped ([c47b1d5](https://github.com/this-is-tobi/rta-plugins/commit/c47b1d5699c27c8f85e5be18818ea61cd726b7ed))
* **vault:** a secret opens from the tree, and comes back from its versions ([3f2aec7](https://github.com/this-is-tobi/rta-plugins/commit/3f2aec731c7f73b9ec47961319a05bcb84821692))
* **vault:** a stored value is drawn in the language it is written in ([7ae1c39](https://github.com/this-is-tobi/rta-plugins/commit/7ae1c393bab2efe929fb26f28199f5d909642e52))
* **vault:** the fields of a secret can be piped ([cbe88a1](https://github.com/this-is-tobi/rta-plugins/commit/cbe88a1c55c0ee37c539320fc58c9225bb4ef960))


### Bug Fixes

* **vault:** a delete, an undelete or a destroy that did nothing says so ([c405887](https://github.com/this-is-tobi/rta-plugins/commit/c4058876c1083713991232d2d8dc051e365c8cb2))
* **vault:** a field that holds an object or a list is shown as its JSON ([cf7d1c3](https://github.com/this-is-tobi/rta-plugins/commit/cf7d1c32848273fc083ac3faaf563bf4db240b17))
* **vault:** a plaintext that is not text comes back, where the call failed ([d720982](https://github.com/this-is-tobi/rta-plugins/commit/d720982bd9b8453a9a9542ec484449402c5c7e9c))
* **vault:** unwrapping a login or an issued credential keeps all of it ([2454eab](https://github.com/this-is-tobi/rta-plugins/commit/2454eabc77e58cca02509683784a1e72e6bee6dd))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.15.0...plugins/vault/v0.16.0) (2026-12-23)


### Features

* **s3:** the overview warns of a bucket nothing was written to for too long ([78cd8c5](https://github.com/this-is-tobi/rta-plugins/commit/78cd8c5c902f2dea5a8756c83c474b8cc4f7a770))
* **vault:** a policy is drawn in the colours of its language ([02f2b7c](https://github.com/this-is-tobi/rta-plugins/commit/02f2b7c5929b1fc2daed88a99b0afbe716f005fc))
* **vault:** a sealed Vault says how far its unseal is, and what opens it ([09acb5e](https://github.com/this-is-tobi/rta-plugins/commit/09acb5ef492f04101eae35fa913bbade9d98c4e3))
* **vault:** the detail of the overview lists the raft servers, the unhealthy ones first ([cfe4f53](https://github.com/this-is-tobi/rta-plugins/commit/cfe4f53cedfab8bf1525543eab91ca5aeb837cf0))
* **vault:** the overview warns of a token near its end ([facf263](https://github.com/this-is-tobi/rta-plugins/commit/facf2635cb522de165448de181f3b476a83d5c58))


### Bug Fixes

* **vault:** a raft that is not healthy is graded on its own line, and names the server first ([20a1cbd](https://github.com/this-is-tobi/rta-plugins/commit/20a1cbdd7170996b1ff31684b06b1983727ad576))
* **vault:** a token refused what it does not need no longer makes the overview amber ([1be5097](https://github.com/this-is-tobi/rta-plugins/commit/1be50975501085f69951e4483abf791116a30764))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.14.3...plugins/vault/v0.15.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **vault:** a url holding a user, a password, a query or a fragment is refused, by a dry run too: the token goes in RTA_VAULT_TOKEN and the url ends with its path. So is a unix:// url: give the address of a TCP listener. An https:// proxy beside an https:// url and ca-file or tls-server-name is refused before the call is made, since Go would check the proxy with the settings meant for Vault: name an http:// proxy, which carries the call with its TLS end to end, or Vault's host in NO_PROXY. For anything that reads the codes, vault.redirected is vault.redirect.refused, vault.tls.plaintext is vault.tls.name.unused, a certificate for another name is vault.tls.name and no longer vault.tls.rejected, a url that cannot be used is vault.url.invalid and no longer vault.conn.failed, a server that answers TLS in the clear is vault.tls.unexpected and no longer vault.conn.failed, and an expired CA file is vault.tls.ca.expired.

### Features

* **vault:** connect through the SDK's Service ([592a060](https://github.com/this-is-tobi/rta-plugins/commit/592a060e2169f7d680000b5f93d2514ac9ed500e))


### Bug Fixes

* **vault:** a restore a standby sends elsewhere is refused, not said to be done ([8f236e7](https://github.com/this-is-tobi/rta-plugins/commit/8f236e707ccfe0ec9db9dbe0597f41d863667e37))
* **vault:** a token with a line break in it is refused as the token's fault ([14e00af](https://github.com/this-is-tobi/rta-plugins/commit/14e00afd4d7b969213a3c41d86c42cbed2c4800f))
* **vault:** an address that answers with a web page is said not to answer as Vault ([9d55098](https://github.com/this-is-tobi/rta-plugins/commit/9d5509820f921fe08a3eff979f5b9cfa25ab1aa9))


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.14.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.14.2...plugins/vault/v0.14.3) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.14.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.14.1...plugins/vault/v0.14.2) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.14.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.14.0...plugins/vault/v0.14.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.13.2...plugins/vault/v0.14.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.13.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.13.1...plugins/vault/v0.13.2) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.13.0...plugins/vault/v0.13.1) (2026-12-20)


### Bug Fixes

* **vault:** no secret is written at a path naming a drawing ([649df38](https://github.com/this-is-tobi/rta-plugins/commit/649df389a15447e59264dd9f636498beb17a2f5c))


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.12.1...plugins/vault/v0.13.0) (2026-12-19)


### Features

* **vault:** a call on a path's or a policy's drawing is handed the call on it ([defad99](https://github.com/this-is-tobi/rta-plugins/commit/defad9938771da0293356f47bb37d386ae0ff30b))


### Bug Fixes

* **vault:** the history a missing version offers is in the mount the call read ([8804e07](https://github.com/this-is-tobi/rta-plugins/commit/8804e07c8435369f72f3567f91bf3ebadb4b5fdc))


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.12.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.12.0...plugins/vault/v0.12.1) (2026-12-19)


### Bug Fixes

* **vault:** a list of policies or entries hands each name over as it is ([015818a](https://github.com/this-is-tobi/rta-plugins/commit/015818ad996244b98952e842811324ce57ec85c0))


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.8...plugins/vault/v0.12.0) (2026-12-18)


### Features

* **vault:** enter on a policy opens its rules ([84fe588](https://github.com/this-is-tobi/rta-plugins/commit/84fe5886c28377ee08ccf589310856b8662f2334))


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.11.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.7...plugins/vault/v0.11.8) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.11.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.6...plugins/vault/v0.11.7) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.11.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.5...plugins/vault/v0.11.6) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.11.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.4...plugins/vault/v0.11.5) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.11.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.3...plugins/vault/v0.11.4) (2026-11-28)


### Dependencies

* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.11.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.2...plugins/vault/v0.11.3) (2026-11-16)


### Dependencies

* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.11.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.1...plugins/vault/v0.11.2) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.11.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.11.0...plugins/vault/v0.11.1) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.8...plugins/vault/v0.11.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* **vault:** plugins.vault.wrap.ttl is wrap.set.ttl.

### Features

* **vault:** a wrap's ttl is its capability's own key, on rta v0.60.0 ([93d01b6](https://github.com/this-is-tobi/rta-plugins/commit/93d01b66327ca623440d56eca6694555d67dc6f6))


### Bug Fixes

* a ca-file is said to replace this machine's trust store, as it does ([464d55f](https://github.com/this-is-tobi/rta-plugins/commit/464d55fd65c64e95a218f1d58a7ed83fa446e365))
* **keycloak,vault:** a forward that carries TLS is said as tunnel-tls, the spelling rta reads ([250e2ff](https://github.com/this-is-tobi/rta-plugins/commit/250e2ff53290e6248a369847c3935634cdb5f681))


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))

## [0.10.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.7...plugins/vault/v0.10.8) (2026-11-07)


### Dependencies

* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.10.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.6...plugins/vault/v0.10.7) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.10.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.5...plugins/vault/v0.10.6) (2026-11-02)


### Dependencies

* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.10.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.4...plugins/vault/v0.10.5) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.10.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.3...plugins/vault/v0.10.4) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.10.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.2...plugins/vault/v0.10.3) (2026-11-01)


### Bug Fixes

* **vault:** a version's number, time and state are valued ([63aeab6](https://github.com/this-is-tobi/rta-plugins/commit/63aeab6530159e9c4f0b49d34000d1a7a69e5075))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.10.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.1...plugins/vault/v0.10.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.10.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.10.0...plugins/vault/v0.10.1) (2026-10-31)


### Bug Fixes

* a hint marks the placeholder it names, which rta 0.52 would otherwise quote ([68242e2](https://github.com/this-is-tobi/rta-plugins/commit/68242e26fb2e3c313fbbad64a907f4d86381dec6))


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.9.4...plugins/vault/v0.10.0) (2026-10-26)


### Features

* **vault:** a refusal of one input names it ([255604e](https://github.com/this-is-tobi/rta-plugins/commit/255604e0656d18166cbe17ceea9e9802ca78c619))


### Bug Fixes

* **vault:** a version that is not there is not said to be a path that is not there ([bb66787](https://github.com/this-is-tobi/rta-plugins/commit/bb66787de90b082a062acb6f34523f607cc3793a))
* **vault:** an answer with no body is refused, not a nil dereference ([e184afb](https://github.com/this-is-tobi/rta-plugins/commit/e184afb0127714d2bc91395a3e8a5037e70ee5d3))


### Code Refactoring

* the plugins read their path inputs with the SDK's plugin.PathInput ([02145de](https://github.com/this-is-tobi/rta-plugins/commit/02145de2e57deab7bc3ea2d22fa1f18796eeddcf))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.9.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.9.3...plugins/vault/v0.9.4) (2026-10-26)


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.9.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.9.2...plugins/vault/v0.9.3) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.9.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.9.1...plugins/vault/v0.9.2) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.9.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.9.0...plugins/vault/v0.9.1) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.8.0...plugins/vault/v0.9.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **vault:** the overview leads with a verdict, says which node serves and how the cluster is

### Features

* **vault:** the overview leads with a verdict, says which node serves and how the cluster is ([d16c469](https://github.com/this-is-tobi/rta-plugins/commit/d16c469a6de569dade925a9a9486b3725c6020a7))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.7.0...plugins/vault/v0.8.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **vault:** a Vault that does not answer is vault.timeout, and the overview waits ten seconds

### Bug Fixes

* **vault:** a Vault that does not answer is vault.timeout, and the overview waits ten seconds ([c633d51](https://github.com/this-is-tobi/rta-plugins/commit/c633d51874841b2e1ae329bbb89b9d8cbeec3650))
* **vault:** the overview tells a token with a use limit that it spends one ([23c0be3](https://github.com/this-is-tobi/rta-plugins/commit/23c0be3cd29d25b0303520e05ebf1837917ea6ee))


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.8...plugins/vault/v0.7.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **vault:** the server's URL is `url`, not `address`, which redis uses for host:port

### Bug Fixes

* **vault:** an empty secret listing says what it is ([72b6449](https://github.com/this-is-tobi/rta-plugins/commit/72b6449abef1759f4e12626228eb511ef5ccf98a))
* **vault:** the server's URL is `url`, not `address`, which redis uses for host:port ([c9fa463](https://github.com/this-is-tobi/rta-plugins/commit/c9fa463b86380570335fc893cdb77d535d32fba4))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.6.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.7...plugins/vault/v0.6.8) (2026-10-17)


### Bug Fixes

* **vault:** a KV v1 mount is listed and mapped from its root, not from metadata ([7c1105f](https://github.com/this-is-tobi/rta-plugins/commit/7c1105f273663b838f0aac5e0eb0f1d73fc5bd3b))
* **vault:** a redirect is refused and named, never followed with the token on it ([8d388eb](https://github.com/this-is-tobi/rta-plugins/commit/8d388eb06d9f5ce0782207d5e5c5d372fdd96e48))
* **vault:** a refused policy list is a classified warning in the detail ([ed6f7df](https://github.com/this-is-tobi/rta-plugins/commit/ed6f7df821fe7e55e9b94368cca9a01d9cab646b))
* **vault:** a sealed vault is one state row and nothing else is asked ([2b40cca](https://github.com/this-is-tobi/rta-plugins/commit/2b40ccaa1e57e1fce263bf826a44d35caa01ccd1))
* **vault:** the overview says a token carries no policy rather than dropping the row ([b9bb2e0](https://github.com/this-is-tobi/rta-plugins/commit/b9bb2e07cc75c297a6428b6003600c3775fff020))


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.6.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.6...plugins/vault/v0.6.7) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.6.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.5...plugins/vault/v0.6.6) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.6.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.4...plugins/vault/v0.6.5) (2026-10-15)


### Bug Fixes

* **vault:** a ca file that cannot be read is ca.unreadable ([ae3b2e5](https://github.com/this-is-tobi/rta-plugins/commit/ae3b2e5f3f182ba8c6ee8ae6bbcc6513e10e1d43))
* **vault:** a refused connection says which port Vault serves on ([80a25bd](https://github.com/this-is-tobi/rta-plugins/commit/80a25bdee170fcccc7f44acef993436cf119cf3f))
* **vault:** refuse a ca file beside an address that is not https ([69d98da](https://github.com/this-is-tobi/rta-plugins/commit/69d98daac316b203ebeae9bd5ee555d6850e2efc))
* **vault:** the guard judges the address the client dials ([ce1071a](https://github.com/this-is-tobi/rta-plugins/commit/ce1071a874c69f45a41a3fe6720ecfc3db6b8157))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.6.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.3...plugins/vault/v0.6.4) (2026-10-14)


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.6.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.2...plugins/vault/v0.6.3) (2026-10-13)


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.6.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.1...plugins/vault/v0.6.2) (2026-10-12)


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.6.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.6.0...plugins/vault/v0.6.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.5.2...plugins/vault/v0.6.0) (2026-10-06)


### Features

* **vault:** kv.get and transit.decrypt declare that they reveal a stored value ([348e3e9](https://github.com/this-is-tobi/rta-plugins/commit/348e3e9a916356f0c6d4fc93def2fbcff12dbecc))
* **vault:** search words, examples and the short flag a tree is typed with ([8e2dc3b](https://github.com/this-is-tobi/rta-plugins/commit/8e2dc3b4a8e7f137e16ee1c1d683057c08d87dab))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.5.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.5.1...plugins/vault/v0.5.2) (2026-10-05)


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.5.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.5.0...plugins/vault/v0.5.1) (2026-10-04)


### Bug Fixes

* **vault:** a certificate macOS refuses for its length names the rule and its fix ([d506551](https://github.com/this-is-tobi/rta-plugins/commit/d506551f4bc19f4ce6719a8d2a5f7cd99697c475))
* **vault:** a certificate the server presented and nothing accepts names the profile ([9e672a0](https://github.com/this-is-tobi/rta-plugins/commit/9e672a0cce2078b5ac938981454d83ce498c0cfb))
* **vault:** a data entry with no key is refused by its place, not by repeating the secret ([2b6c3d1](https://github.com/this-is-tobi/rta-plugins/commit/2b6c3d1088d6108cbcef48affccf59a521174a47))
* **vault:** a name that does not draw as itself is listed quoted, not drawn as another ([247428e](https://github.com/this-is-tobi/rta-plugins/commit/247428e3b000236ab5e2f0804282e3cd3e6384bb))
* **vault:** a refusal the Vault gave names the profile, and its status check reaches that Vault ([1afc460](https://github.com/this-is-tobi/rta-plugins/commit/1afc46023649103ba42553b7db159f043482793f))
* **vault:** a refusal's message is one line, whatever shape Vault answers in ([1419164](https://github.com/this-is-tobi/rta-plugins/commit/141916422ec654af668d33733779fd345bf690b3))
* **vault:** a restore's read-back that failed is one line naming the profile ([5b533e9](https://github.com/this-is-tobi/rta-plugins/commit/5b533e9a685a00240bf5d21c109ad88a8865cce6))
* **vault:** a token that never expires is not shown as out of time ([f8c0ad1](https://github.com/this-is-tobi/rta-plugins/commit/f8c0ad16e0aef7691a6817c9cf0514fd0e40d6d5))
* **vault:** an overview row for a read that failed is one line naming the profile ([886dbb6](https://github.com/this-is-tobi/rta-plugins/commit/886dbb69fd7628126b0c17a8c182e45fd0c070f3))
* **vault:** an overview that read nothing says why, unless it was the token's policy ([d70c8fb](https://github.com/this-is-tobi/rta-plugins/commit/d70c8fb85256434f9eb92180e0a96d1fc35db2ad))
* **vault:** the listing and status check a policy or a snapshot offers reach the Vault it came from ([1ab44b4](https://github.com/this-is-tobi/rta-plugins/commit/1ab44b4df0cc7ee1f8373f5d0fb6b2eb5a428919))
* **vault:** the refusal of the token lookup does not send its reader back to the token lookup ([a61975e](https://github.com/this-is-tobi/rta-plugins/commit/a61975e150b12b8e0be87293eda8fbab01e06829))
* **vault:** the snapshot, restore and wrap refusals name the profile, not the end of its forward ([f588bb5](https://github.com/this-is-tobi/rta-plugins/commit/f588bb54065bd7f8f29a7eef0d60d55ac74e5ed8))
* **vault:** the versions argument says its numbers are written as text ([565e1e4](https://github.com/this-is-tobi/rta-plugins/commit/565e1e4b01c68f8a01cc20b7015cffbdb2f5ba67))
* **vault:** what a tool says about itself is written for the agent that reads it ([a4584f8](https://github.com/this-is-tobi/rta-plugins/commit/a4584f8562a73d76644980a5c24d7d76c6b1f9fa))


### Performance Improvements

* **vault:** a call is one attempt, so a down Vault answers at once, not four seconds late ([2376443](https://github.com/this-is-tobi/rta-plugins/commit/2376443be2c00f5efca8c037988e4a176a64d335))


### Code Refactoring

* **vault:** name a certificate's names and the TLS-only answer with the SDK's helpers ([11f6092](https://github.com/this-is-tobi/rta-plugins/commit/11f6092c1e53eea7b3fc4e399b2725b1658eb79d))
* **vault:** the refusal for a certificate checked at a forward's end is the SDK's ([796ff48](https://github.com/this-is-tobi/rta-plugins/commit/796ff48fac87c9434f9e6aa06ad2b552c0a94227))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.18...plugins/vault/v0.5.0) (2026-10-03)


### Features

* **vault:** tls-server-name checks a forwarded Vault's certificate for its own name ([d33b9e7](https://github.com/this-is-tobi/rta-plugins/commit/d33b9e7a7c9def911009ac7c27a52efac7f14564))


### Bug Fixes

* **vault:** a certificate is read before the dial, whatever names the certificate holds ([c9dd9d8](https://github.com/this-is-tobi/rta-plugins/commit/c9dd9d853a7a22451cca0286520586607affee5c))
* **vault:** a connection failure is read by rta's SDK, a revoked certificate never as untrusted ([9efc9cd](https://github.com/this-is-tobi/rta-plugins/commit/9efc9cd6710c3e4186e949a287d40185955c4b9a))
* **vault:** a snapshot's restore line and receipts name the profile, never a forward's end ([5a8a244](https://github.com/this-is-tobi/rta-plugins/commit/5a8a244bb9c27c4802399a2c1c0c82afb7384357))
* **vault:** ca-file resolves a leading ~, as the other paths do ([42294d5](https://github.com/this-is-tobi/rta-plugins/commit/42294d56300c125b9039b87f2b54191e817a20b4))


### Code Refactoring

* **vault:** hints name settings, the explain page and a DNS lookup in the SDK's words ([7849199](https://github.com/this-is-tobi/rta-plugins/commit/7849199be52ffe4e727bcaa7463b06edc80ff3a6))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.4.18](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.17...plugins/vault/v0.4.18) (2026-09-29)


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.4.17](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.16...plugins/vault/v0.4.17) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.4.16](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.15...plugins/vault/v0.4.16) (2026-09-28)


### Bug Fixes

* **vault:** a ca-file that cannot be used names ca-file as its reader sets it ([8021f3f](https://github.com/this-is-tobi/rta-plugins/commit/8021f3fe959141c9aa8ea658663096634da75cd6))
* **vault:** a name DNS cannot resolve is named, with the lookup that shows what DNS returns ([4031ec6](https://github.com/this-is-tobi/rta-plugins/commit/4031ec6bece47261234f662c46cdc613b1125d48))
* **vault:** an untrusted certificate names ca-file as the operator's setting, never as passed ([e88eb3b](https://github.com/this-is-tobi/rta-plugins/commit/e88eb3b9b1417bc81800e369e56b54264a58a933))
* **vault:** the snapshot receipt names a restore into the Vault the snapshot came from ([a5116c8](https://github.com/this-is-tobi/rta-plugins/commit/a5116c8dba55d95bc8d281386b6f373411e98bc6))


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.4.15](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.14...plugins/vault/v0.4.15) (2026-09-28)


### Bug Fixes

* **vault:** a message names capabilities and inputs the way its reader's surface gives them ([b97c52d](https://github.com/this-is-tobi/rta-plugins/commit/b97c52dc862be543ab44e19547bc4d4174377a46))
* **vault:** a name DNS cannot resolve is reported as that, not as nothing listening ([5076a31](https://github.com/this-is-tobi/rta-plugins/commit/5076a313b1f13e91e1936e7cbea0ba6ebefc191b))
* **vault:** a refused request points at vault.token.status, a capability rta has ([a896dd3](https://github.com/this-is-tobi/rta-plugins/commit/a896dd3428bbc888bdd786bffa032bdd01a4c562))
* **vault:** a truncated tree points at the path argument, which the CLI takes by its place ([5e3f418](https://github.com/this-is-tobi/rta-plugins/commit/5e3f418f5bbb4e4fad6493aa5d9dddaa5946c71d))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.4.14](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.13...plugins/vault/v0.4.14) (2026-09-27)


### Bug Fixes

* **vault:** a kv set or wrap set preview of one field counts it as "1 field" ([89c2d45](https://github.com/this-is-tobi/rta-plugins/commit/89c2d45abdbce0df57b5020420e1a0414ab122f4))
* **vault:** a tree holding one secret or one folder counts it in the singular ([4478fe0](https://github.com/this-is-tobi/rta-plugins/commit/4478fe0fe281d066699ebaf0288c3a510af04db1))


### Code Refactoring

* **vault:** each byte count reaches format.Bytes as the integer it arrives as ([0423e3c](https://github.com/this-is-tobi/rta-plugins/commit/0423e3c3884c85f4ede672accfbb1e229f893a9e))


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.4.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.12...plugins/vault/v0.4.13) (2026-09-26)


### Code Refactoring

* **vault:** say that unknownMount's silence is deliberate ([0683a19](https://github.com/this-is-tobi/rta-plugins/commit/0683a197c33f99dc5d8a7721b83f25b778eca7d8))
* **vault:** take the tilde rule from the SDK rather than keeping a copy ([2249703](https://github.com/this-is-tobi/rta-plugins/commit/22497032970e84c1848e5378a1914d066ae4d869))


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.4.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.11...plugins/vault/v0.4.12) (2026-09-22)


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.4.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.10...plugins/vault/v0.4.11) (2026-09-21)


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.4.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.9...plugins/vault/v0.4.10) (2026-09-20)


### Bug Fixes

* **vault:** overview says which read failed, instead of dropping its row ([3121493](https://github.com/this-is-tobi/rta-plugins/commit/312149339e84b57415ec04d38153d0a0fad9f9cd))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.4.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.8...plugins/vault/v0.4.9) (2026-09-19)


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.4.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.7...plugins/vault/v0.4.8) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.4.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.6...plugins/vault/v0.4.7) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.4.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.5...plugins/vault/v0.4.6) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## [0.4.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.4...plugins/vault/v0.4.5) (2026-09-13)


### Dependencies

* every plugin builds against rta v0.18.0 ([bc1a072](https://github.com/this-is-tobi/rta-plugins/commit/bc1a0726f923dea40b71355ffabb5395eef9f827))

## [0.4.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.3...plugins/vault/v0.4.4) (2026-09-11)


### Dependencies

* every plugin builds against rta v0.17.0 ([0280b69](https://github.com/this-is-tobi/rta-plugins/commit/0280b699951f4b1c85a5c125f8c01789a65062a5))

## [0.4.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.2...plugins/vault/v0.4.3) (2026-09-09)


### Dependencies

* every plugin builds against rta v0.16.0 ([587bb90](https://github.com/this-is-tobi/rta-plugins/commit/587bb9059aa623bab8a88a9b5556f0c6f5320037))

## [0.4.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.1...plugins/vault/v0.4.2) (2026-09-08)


### Bug Fixes

* **vault:** bind the mount on kv and transit capabilities ([16555c6](https://github.com/this-is-tobi/rta-plugins/commit/16555c69839d72495140c1fa4b995cab6830d3d0))


### Dependencies

* every plugin builds against rta v0.15.0 ([a8203b7](https://github.com/this-is-tobi/rta-plugins/commit/a8203b7c0377c3c9440dd1940a34d74679840270))

## [0.4.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.4.0...plugins/vault/v0.4.1) (2026-09-07)


### Bug Fixes

* **vault:** a mount that does not exist is named, not shown as an empty one ([7331134](https://github.com/this-is-tobi/rta-plugins/commit/7331134b1d4c3d80acf913dedbdcaab7ae8e3abc))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.3.2...plugins/vault/v0.4.0) (2026-09-06)


### Features

* **vault:** a secret's versions can be listed, read back, deleted, undeleted and destroyed ([784f19a](https://github.com/this-is-tobi/rta-plugins/commit/784f19a3c7d5e2285602c7c3be2669d579b982b7))


### Dependencies

* every plugin builds against rta v0.14.0 ([4165a34](https://github.com/this-is-tobi/rta-plugins/commit/4165a3402bcbcbb4065a292d74942ebaa96950b2))

## [0.3.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.3.1...plugins/vault/v0.3.2) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.13.0 ([5b90f0f](https://github.com/this-is-tobi/rta-plugins/commit/5b90f0fa7f7ab18769820df68d51cee0041fe3cd))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.3.0...plugins/vault/v0.3.1) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.12.0 ([887d933](https://github.com/this-is-tobi/rta-plugins/commit/887d933329fad6206abdcd576ebe509915c46931))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.2.1...plugins/vault/v0.3.0) (2026-09-06)


### Features

* what moves a whole store, or mints an identity, is declared for the person at the terminal ([858d399](https://github.com/this-is-tobi/rta-plugins/commit/858d3998105b6799a534522daf3114bc0c80126d))


### Dependencies

* every plugin builds against rta v0.11.0 ([e2a63c9](https://github.com/this-is-tobi/rta-plugins/commit/e2a63c9e32dfa8f8a969ea47ee77a8a5540af691))

## [0.2.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.2.0...plugins/vault/v0.2.1) (2026-09-05)


### Dependencies

* every plugin builds against rta v0.10.0 ([f3dd4b3](https://github.com/this-is-tobi/rta-plugins/commit/f3dd4b32fe9ac781906511658718d80329192f07))
* every plugin builds against rta v0.9.0 ([55d5047](https://github.com/this-is-tobi/rta-plugins/commit/55d504748e26a08aa25bcb300d90a136fbab7395))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/vault/v0.1.0...plugins/vault/v0.2.0) (2026-09-05)


### Features

* every preference an operator would set once is a config key ([a9f77b0](https://github.com/this-is-tobi/rta-plugins/commit/a9f77b0cd0f77ed080809d576e9a09027a0913ec))


### Dependencies

* every plugin builds against rta at its own name ([cc611ce](https://github.com/this-is-tobi/rta-plugins/commit/cc611ce000918ec4309ee33cfc6e4ee8315c69cd))

## 0.1.0 (2026-09-04)


### Dependencies

* the plugins become modules of this repository, pinned to rta v0.6.0 ([0428e9d](https://github.com/this-is-tobi/rta-plugins/commit/0428e9d8fda18d74bc1e76ecf1ffb5d5469d853c))
