# Changelog

## [0.18.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.12...plugins/keycloak/v0.18.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.17.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.11...plugins/keycloak/v0.17.12) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.17.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.10...plugins/keycloak/v0.17.11) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.17.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.9...plugins/keycloak/v0.17.10) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.17.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.8...plugins/keycloak/v0.17.9) (2026-12-29)


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.17.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.7...plugins/keycloak/v0.17.8) (2026-12-29)


### Bug Fixes

* **keycloak:** a flow or a realm named as a step in an address is refused ([bc18609](https://github.com/this-is-tobi/rta-plugins/commit/bc1860950800ce31eb5aba9f1c41c4b06edc4842))
* **keycloak:** a second factor is required only where no browser login gets past it ([589137d](https://github.com/this-is-tobi/rta-plugins/commit/589137dddf0c2d2ac5d9417bb48414e62c306f14))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.17.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.6...plugins/keycloak/v0.17.7) (2026-12-28)


### Code Refactoring

* **keycloak:** what a connection's refusals say is the Service's ([b9c6645](https://github.com/this-is-tobi/rta-plugins/commit/b9c66458e771e4f392607cc0fd594f90bd5ee082))
* where a credential is read from is the SDK's to say ([275c132](https://github.com/this-is-tobi/rta-plugins/commit/275c1323ad27322b950ac7ceaf6e3f97f975c42e))


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.17.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.5...plugins/keycloak/v0.17.6) (2026-12-27)


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.17.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.4...plugins/keycloak/v0.17.5) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.87.0 ([f236022](https://github.com/this-is-tobi/rta-plugins/commit/f2360227447e1a807f2dd056a682958a3e226d8a))

## [0.17.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.3...plugins/keycloak/v0.17.4) (2026-12-26)


### Bug Fixes

* **keycloak:** a client whose service account is off is not told its secret is wrong ([20266ce](https://github.com/this-is-tobi/rta-plugins/commit/20266cef7d0d28cd6c3510da32b027083e02b1c6))
* **keycloak:** a token refused for want of a client scope is not blamed on the clock ([b5f98c6](https://github.com/this-is-tobi/rta-plugins/commit/b5f98c6569ea59e42db3af959acbc34b43896aaf))


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.17.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.2...plugins/keycloak/v0.17.3) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.17.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.1...plugins/keycloak/v0.17.2) (2026-12-25)


### Bug Fixes

* **keycloak:** a list cut at its limit no longer claims to be whole ([ac8640a](https://github.com/this-is-tobi/rta-plugins/commit/ac8640a34c8e721def0f0cc1cf231e9f4e472523))
* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.17.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.17.0...plugins/keycloak/v0.17.1) (2026-12-24)


### Bug Fixes

* **keycloak:** an agent is given each detail of the audit whole ([dfe8d38](https://github.com/this-is-tobi/rta-plugins/commit/dfe8d38e7fcf9d8f7fe8567e32dd52b69a3340a4))
* **keycloak:** more than a hundred holders of a role are not counted as a hundred ([e78fe79](https://github.com/this-is-tobi/rta-plugins/commit/e78fe79071fb291e8b9fa9b0aea42e46fd20024b))
* **keycloak:** the audit names who administers the master realm ([ae837d9](https://github.com/this-is-tobi/rta-plugins/commit/ae837d92a5bca2f614be3924ffb3612144ccccd1))


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.16.0...plugins/keycloak/v0.17.0) (2026-12-24)


### Features

* **keycloak:** an audit that could not make every check fails after its page ([ca8dac3](https://github.com/this-is-tobi/rta-plugins/commit/ca8dac3e6559820e7010dbd2af991ddf7cad7640))


### Bug Fixes

* **keycloak:** the audit's overall line counts the checks that could not be made ([12ed0e9](https://github.com/this-is-tobi/rta-plugins/commit/12ed0e9a75435199d23a0a3f4c32480c72017e10))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.15.0...plugins/keycloak/v0.16.0) (2026-12-23)


### Features

* **keycloak:** the overview says how many logins failed in the last day ([15b787c](https://github.com/this-is-tobi/rta-plugins/commit/15b787cdca60408243b4b654464837f1323301d0))
* **keycloak:** the overview's settings are on its page, and its rows open ([48dd872](https://github.com/this-is-tobi/rta-plugins/commit/48dd87230bff3252c7ec49fa96ddcad2ef160555))


### Bug Fixes

* **keycloak:** a line is coloured by what it means and not by a name in it ([53d182d](https://github.com/this-is-tobi/rta-plugins/commit/53d182d46b61533b6a97b43b7d85222341e2e034))
* **keycloak:** a realm whose settings are withheld is not called disabled ([5710b24](https://github.com/this-is-tobi/rta-plugins/commit/5710b247adb60522a81b42b6daca06cd4a169134))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.14.1...plugins/keycloak/v0.15.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **keycloak:** a url holding a user, a password, a query or a fragment is refused. keycloak.tls.plaintext is keycloak.tls.name.unused, a certificate for another name is keycloak.tls.name and no longer keycloak.tls.rejected, a server that answers TLS in the clear is keycloak.tls.unexpected and no longer keycloak.conn.failed, and an expired CA in ca-file is keycloak.tls.ca.expired. An https:// proxy beside an https:// url and ca-file, tls-server-name or a trusted certificate is refused before the call is made, a proxy that same CA vouches for included: Go would check the proxy with the settings meant for Keycloak. An http:// proxy carries the call with its TLS end to end, and NO_PROXY naming Keycloak's host goes without one.

### Features

* **keycloak:** connect through the SDK's Service ([6efd9e6](https://github.com/this-is-tobi/rta-plugins/commit/6efd9e69b988a8c7a3fffc2d47da07880462f6f7))


### Bug Fixes

* **keycloak:** keep a secret or token the server echoes out of refusals ([90874f0](https://github.com/this-is-tobi/rta-plugins/commit/90874f027898478f5cf2b8edcd3a79f0652f5be9))
* **keycloak:** reach a Keycloak served under /auth through a forward ([db3c253](https://github.com/this-is-tobi/rta-plugins/commit/db3c2538d44345d5941157f3133aa87e11283ef8))


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.14.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.14.0...plugins/keycloak/v0.14.1) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.13.1...plugins/keycloak/v0.14.0) (2026-12-22)


### Features

* **keycloak:** never cut a client's flows or its redirect URIs ([402a357](https://github.com/this-is-tobi/rta-plugins/commit/402a3578a4fae206a195e049b2e6df16781f31f1))


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.13.0...plugins/keycloak/v0.13.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.12.4...plugins/keycloak/v0.13.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.12.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.12.3...plugins/keycloak/v0.12.4) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.12.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.12.2...plugins/keycloak/v0.12.3) (2026-12-20)


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.12.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.12.1...plugins/keycloak/v0.12.2) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.12.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.12.0...plugins/keycloak/v0.12.1) (2026-12-19)


### Bug Fixes

* **keycloak:** every list of names hands each name over as it is ([2389473](https://github.com/this-is-tobi/rta-plugins/commit/2389473a2672bafe385e9b5c06d2e826b680b35f))


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.8...plugins/keycloak/v0.12.0) (2026-12-18)


### Features

* **keycloak:** enter on a list opens the row's own page ([003c048](https://github.com/this-is-tobi/rta-plugins/commit/003c04889aba5dc3c91bd1f0196d3a80d6022381))


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.11.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.7...plugins/keycloak/v0.11.8) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.11.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.6...plugins/keycloak/v0.11.7) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.11.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.5...plugins/keycloak/v0.11.6) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.11.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.4...plugins/keycloak/v0.11.5) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.11.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.3...plugins/keycloak/v0.11.4) (2026-11-28)


### Dependencies

* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.11.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.2...plugins/keycloak/v0.11.3) (2026-11-16)


### Dependencies

* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.11.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.1...plugins/keycloak/v0.11.2) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.11.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.11.0...plugins/keycloak/v0.11.1) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.10.5...plugins/keycloak/v0.11.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* **keycloak:** plugins.keycloak.limit is user.list.limit, session.list.limit, event.list.limit, event.admin.limit or audit.limit.

### Features

* **keycloak:** each listing's limit is a key of its own, on rta v0.60.0 ([9003b72](https://github.com/this-is-tobi/rta-plugins/commit/9003b7254f02ee9b990721343f9df2caea0a875c))


### Bug Fixes

* a ca-file is said to replace this machine's trust store, as it does ([464d55f](https://github.com/this-is-tobi/rta-plugins/commit/464d55fd65c64e95a218f1d58a7ed83fa446e365))
* **keycloak,qdrant:** a named ca keeps the proxy, http/2 and the timeouts ([b8c96c2](https://github.com/this-is-tobi/rta-plugins/commit/b8c96c2bdd9e87f410fe688fdc075cd1ae217018))
* **keycloak,vault:** a forward that carries TLS is said as tunnel-tls, the spelling rta reads ([250e2ff](https://github.com/this-is-tobi/rta-plugins/commit/250e2ff53290e6248a369847c3935634cdb5f681))


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))

## [0.10.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.10.4...plugins/keycloak/v0.10.5) (2026-11-07)


### Dependencies

* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.10.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.10.3...plugins/keycloak/v0.10.4) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.10.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.10.2...plugins/keycloak/v0.10.3) (2026-11-02)


### Dependencies

* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.10.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.10.1...plugins/keycloak/v0.10.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.10.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.10.0...plugins/keycloak/v0.10.1) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.9.2...plugins/keycloak/v0.10.0) (2026-11-01)


### Features

* **keycloak:** a time keeps the milliseconds Keycloak records ([0740bcb](https://github.com/this-is-tobi/rta-plugins/commit/0740bcbc23dfafa145853da43bae6f7ac87fa29c))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.9.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.9.1...plugins/keycloak/v0.9.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.9.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.9.0...plugins/keycloak/v0.9.1) (2026-10-31)


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.8.3...plugins/keycloak/v0.9.0) (2026-10-26)


### Features

* **keycloak:** a refusal of one input names it ([cd57ad8](https://github.com/this-is-tobi/rta-plugins/commit/cd57ad85020a0019f965dc759223c706ad38e201))


### Code Refactoring

* the plugins read their path inputs with the SDK's plugin.PathInput ([02145de](https://github.com/this-is-tobi/rta-plugins/commit/02145de2e57deab7bc3ea2d22fa1f18796eeddcf))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.8.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.8.2...plugins/keycloak/v0.8.3) (2026-10-26)


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.8.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.8.1...plugins/keycloak/v0.8.2) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.8.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.8.0...plugins/keycloak/v0.8.1) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.7.0...plugins/keycloak/v0.8.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **keycloak:** a script or an agent that matches the code of a keycloak failure changes `keycloak.token.rejected` to `keycloak.token.auth.failed` and `keycloak.auth.grant` to `keycloak.grant.denied`, and matches `keycloak.request.failed` where the token endpoint answered with a server error, a rate limit or something that is no OAuth refusal: that was `keycloak.auth.failed`. A keycloak.overview or keycloak.audit whose token the Admin API refused on a read after the first is an error and no longer a page. The messages of the codes that were renamed are the same. No README changes, since no declaration names these codes.

### Bug Fixes

* **keycloak:** a refused token is auth.failed, a refused grant denied, an outage neither ([dccac0c](https://github.com/this-is-tobi/rta-plugins/commit/dccac0c101d8789d98b73ed95d00cea86a68f482))


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.6.0...plugins/keycloak/v0.7.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **keycloak:** lead the glance with a verdict and end it with the realm

### Features

* **keycloak:** lead the glance with a verdict and end it with the realm ([cc0f43d](https://github.com/this-is-tobi/rta-plugins/commit/cc0f43d1894b86a953a532cb579b8584004bc88f))


### Bug Fixes

* **keycloak:** a protection that is off is a warning on the tile, a disabled realm the only failure ([dfefc27](https://github.com/this-is-tobi/rta-plugins/commit/dfefc2794dc12898b203ffaef45e7d5337ed36e7))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.5.4...plugins/keycloak/v0.6.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **keycloak:** poll the realm, the users and the sessions, and read the clients only with detail

### Bug Fixes

* **keycloak:** poll the realm, the users and the sessions, and read the clients only with detail ([87aa9f7](https://github.com/this-is-tobi/rta-plugins/commit/87aa9f74c009e3a98ebadf9b4f11d482da0d424b))


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.5.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.5.3...plugins/keycloak/v0.5.4) (2026-10-18)


### Bug Fixes

* **keycloak:** an empty listing says what it is ([6f15dea](https://github.com/this-is-tobi/rta-plugins/commit/6f15dea1f6972c89b3d59ebf74a1d720707d695b))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.5.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.5.2...plugins/keycloak/v0.5.3) (2026-10-17)


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.5.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.5.1...plugins/keycloak/v0.5.2) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.5.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.5.0...plugins/keycloak/v0.5.1) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.4.4...plugins/keycloak/v0.5.0) (2026-10-15)


### ⚠ BREAKING CHANGES

* **keycloak:** a grant for a profile's reads, as `grant issue` makes by default, no longer covers these five capabilities. They need a grant of their own, and `--safety write` on `grant issue` includes them.

### Features

* **keycloak:** the people in a realm are behind a grant ([f1e976e](https://github.com/this-is-tobi/rta-plugins/commit/f1e976e32de9b9c2f14b30dfb77922fae9b2461b))


### Bug Fixes

* **keycloak:** a redirect is refused, never followed with the secret in hand ([79cb4a7](https://github.com/this-is-tobi/rta-plugins/commit/79cb4a76b67b5a663d6b758130fa6825134a1561))
* **keycloak:** a refused connection says which ports it serves on ([a4b55ef](https://github.com/this-is-tobi/rta-plugins/commit/a4b55ef7cdbda0324b29538086137259cab6554f))
* **keycloak:** refuse a ca file beside a url that is not https ([69fcd9b](https://github.com/this-is-tobi/rta-plugins/commit/69fcd9bc7d478f64f37b78affb918ce119908a40))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.4.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.4.3...plugins/keycloak/v0.4.4) (2026-10-14)


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.4.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.4.2...plugins/keycloak/v0.4.3) (2026-10-13)


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.4.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.4.1...plugins/keycloak/v0.4.2) (2026-10-12)


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.4.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.4.0...plugins/keycloak/v0.4.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.3.1...plugins/keycloak/v0.4.0) (2026-10-06)


### Features

* **keycloak:** search words, examples and short flags for who and where ([fa66d9e](https://github.com/this-is-tobi/rta-plugins/commit/fa66d9ec6769aa8d38d2f4bdbb229396b79bc41e))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.3.0...plugins/keycloak/v0.3.1) (2026-10-05)


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.2.0...plugins/keycloak/v0.3.0) (2026-10-04)


### ⚠ BREAKING CHANGES

* **keycloak:** the `max` input and the `max` configuration key are now `limit`. A configuration that sets `max` under the keycloak plugin is reported as setting nothing.

### Features

* **keycloak:** the row bound is `limit`, and a listing cut off at it says so ([28205e7](https://github.com/this-is-tobi/rta-plugins/commit/28205e74745954c79a02dcbc141ff0ef906cce72))


### Bug Fixes

* **keycloak:** a certificate macOS refuses for its length names the rule and its fix ([9e20ee1](https://github.com/this-is-tobi/rta-plugins/commit/9e20ee1c42d66439b7518155f3761b69edf10946))
* **keycloak:** a certificate the server presented and nothing accepts names the profile ([2ffb212](https://github.com/this-is-tobi/rta-plugins/commit/2ffb2127c223cce5d5660c78800a31385eda3462))
* **keycloak:** a name holding an escape or a newline is listed quoted, not cleaned into another ([8726ed5](https://github.com/this-is-tobi/rta-plugins/commit/8726ed500ec4a79459c9254ac7dcc9e27aa46926))
* **keycloak:** a refusal the server gave names the profile, not the end of its forward ([5621322](https://github.com/this-is-tobi/rta-plugins/commit/5621322dbfda2d9232512ffe35c3b9f655082091))
* **keycloak:** an address a proxy's header supplied is listed quoted, not cleaned into another ([43cb7d3](https://github.com/this-is-tobi/rta-plugins/commit/43cb7d30d10b0af20ebf833c7c4ed720dfc2c213))
* **keycloak:** plain HTTP to a server that answers with a TLS alert is named, not "could not reach" ([16e137c](https://github.com/this-is-tobi/rta-plugins/commit/16e137cf6a5927d310075a6f211d026b476791a5))


### Code Refactoring

* **keycloak:** name the profile, its forward and a certificate's names with the SDK's helpers ([9746353](https://github.com/this-is-tobi/rta-plugins/commit/9746353a7c7055398fa52e31ca39b6f3949725a4))
* **keycloak:** the forward's name refusal is the SDK's, under keycloak.tls.forward ([26ba9c9](https://github.com/this-is-tobi/rta-plugins/commit/26ba9c9f64fa67cb7c16438b5af397b6246befd2))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.13...plugins/keycloak/v0.2.0) (2026-10-03)


### Features

* **keycloak:** tls-server-name checks a forwarded server's certificate for its own name ([44e244b](https://github.com/this-is-tobi/rta-plugins/commit/44e244b54b06abd70ec9734210c62086c93e5c15))


### Bug Fixes

* **keycloak:** a certificate is read before the dial, whatever names the certificate holds ([a41a347](https://github.com/this-is-tobi/rta-plugins/commit/a41a347e2c67b615fe86f0a23e43d4911708955c))
* **keycloak:** a hang-up on plain HTTP names the scheme and where it is changed ([675b385](https://github.com/this-is-tobi/rta-plugins/commit/675b385a105e3b4d4e3ca07e90412ec2f83cb8fc))
* **keycloak:** a listing a refusal offers reads the realm the call read ([f3e2c6c](https://github.com/this-is-tobi/rta-plugins/commit/f3e2c6c6e60af7a02421b3ad7ed71456880e5dde))
* **keycloak:** a refused or missing secret names the variable the call read it from ([2136791](https://github.com/this-is-tobi/rta-plugins/commit/21367916854b043384634c9f8efd8c4472d3fbf3))
* **keycloak:** only a certificate no CA here vouches for is answered with the CA file to name ([61a7718](https://github.com/this-is-tobi/rta-plugins/commit/61a771830bbae034975c8b3225edd8e7263c7c3d))


### Code Refactoring

* **keycloak:** hints name settings, the explain page and a DNS lookup in the SDK's words ([04e7c5d](https://github.com/this-is-tobi/rta-plugins/commit/04e7c5d6eec2fa6f90be3d856a43a29cb82eb478))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.1.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.12...plugins/keycloak/v0.1.13) (2026-09-29)


### Bug Fixes

* **keycloak:** a ca-file that cannot be used says what it must hold, named as its reader sets it ([8ac268e](https://github.com/this-is-tobi/rta-plugins/commit/8ac268ed06c6bd8d30ca9d5a7fa9c13ad8f7b0f3))
* **keycloak:** a certificate macOS does not trust is answered with the CA, not "could not reach" ([f66feed](https://github.com/this-is-tobi/rta-plugins/commit/f66feed10b555f74842993d0f6c143ceb9bc1309))
* **keycloak:** a server no route reaches is named as unreachable, not as a port nothing hears ([1afd0fe](https://github.com/this-is-tobi/rta-plugins/commit/1afd0fea768097621cf861329c31d6079b6e19cb))
* **keycloak:** an untrusted certificate names ca-file as the operator's setting, never as passed ([e25e992](https://github.com/this-is-tobi/rta-plugins/commit/e25e99271222341c2cc87600800d0ef148ba0c91))
* **keycloak:** ca-file resolves a leading ~, as the other paths do ([aecfc99](https://github.com/this-is-tobi/rta-plugins/commit/aecfc99669998f5fa8cbe58f13f5f41dbad68769))
* **keycloak:** the token and connection refusals name each setting as their reader changes it ([062f2f4](https://github.com/this-is-tobi/rta-plugins/commit/062f2f428c7e9fa3d212a16b8bb53ba1ccf62abf))


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.1.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.11...plugins/keycloak/v0.1.12) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.1.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.10...plugins/keycloak/v0.1.11) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.1.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.9...plugins/keycloak/v0.1.10) (2026-09-28)


### Bug Fixes

* **keycloak:** a message names capabilities and inputs the way its reader's surface gives them ([17b5064](https://github.com/this-is-tobi/rta-plugins/commit/17b50641c33aba74c28dc72f82e4920da80d4851))
* **keycloak:** a name DNS cannot resolve is reported as that, not as nothing listening ([9b25c58](https://github.com/this-is-tobi/rta-plugins/commit/9b25c5893a4a945ae846953288ce9404440a9cf0))
* **keycloak:** an MFA coverage line over one enabled user counts it in the singular ([c11f53e](https://github.com/this-is-tobi/rta-plugins/commit/c11f53ec0546960b4fa3914c48e24e8495969421))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.1.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.8...plugins/keycloak/v0.1.9) (2026-09-27)


### Bug Fixes

* **keycloak:** a lockout, reuse or audit bound of one is counted in the singular ([8f09dc9](https://github.com/this-is-tobi/rta-plugins/commit/8f09dc97ccdbede686bd854610df22dea0ec0f9d))


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.1.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.7...plugins/keycloak/v0.1.8) (2026-09-26)


### Code Refactoring

* **keycloak:** a tagged switch on the count ([f743aef](https://github.com/this-is-tobi/rta-plugins/commit/f743aef33808c5ee1e214266609b2aa689ceed17))


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.1.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.6...plugins/keycloak/v0.1.7) (2026-09-22)


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.1.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.5...plugins/keycloak/v0.1.6) (2026-09-21)


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.1.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.4...plugins/keycloak/v0.1.5) (2026-09-20)


### Bug Fixes

* **keycloak:** a check the audit could not run is reported, not counted as clean ([0a06215](https://github.com/this-is-tobi/rta-plugins/commit/0a0621548c25c0148618bb9228b920c45f1e9edc))


### Code Refactoring

* **keycloak:** drop a type and a helper nothing calls ([259dcb1](https://github.com/this-is-tobi/rta-plugins/commit/259dcb17fb9e4c49aa7c4e89f1c76026992a800d))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.1.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.3...plugins/keycloak/v0.1.4) (2026-09-19)


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.1.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.2...plugins/keycloak/v0.1.3) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.1.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.1...plugins/keycloak/v0.1.2) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.1.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/keycloak/v0.1.0...plugins/keycloak/v0.1.1) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## 0.1.0 (2026-09-13)


### Features

* **keycloak:** users, clients, flows, sessions, events, and a realm audited against named controls ([13ea187](https://github.com/this-is-tobi/rta-plugins/commit/13ea187c9e0e797c853aa80c4415cf9d04614c73))
