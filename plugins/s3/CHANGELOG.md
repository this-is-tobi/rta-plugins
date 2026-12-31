# Changelog

## [0.21.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.13...plugins/s3/v0.21.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.20.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.12...plugins/s3/v0.20.13) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.20.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.11...plugins/s3/v0.20.12) (2026-12-30)


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.20.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.10...plugins/s3/v0.20.11) (2026-12-30)


### Bug Fixes

* **s3:** never offer to remove the object a copy is of, and name the bucket that is missing ([03276b2](https://github.com/this-is-tobi/rta-plugins/commit/03276b25f6d143004e0b3a1f62073e3433064749))


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.20.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.9...plugins/s3/v0.20.10) (2026-12-29)


### Bug Fixes

* **s3:** count every object, and say its key and storage class ([d365ff1](https://github.com/this-is-tobi/rta-plugins/commit/d365ff100337b374c2354c3c1629cd43e932671c))
* **s3:** say which objects a download leaves out ([fd5b9a4](https://github.com/this-is-tobi/rta-plugins/commit/fd5b9a4080105320e1bcbc27768b1dd7571e9e24))

## [0.20.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.8...plugins/s3/v0.20.9) (2026-12-29)


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.20.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.7...plugins/s3/v0.20.8) (2026-12-29)


### Bug Fixes

* **s3:** a folder is on one page of a listing, whatever its name ([6b6c278](https://github.com/this-is-tobi/rta-plugins/commit/6b6c278206786e589b0eb56630dd793a8c1d961d))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.20.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.6...plugins/s3/v0.20.7) (2026-12-28)


### Code Refactoring

* **s3:** a dial that is refused is worded by the Service ([9dffbdd](https://github.com/this-is-tobi/rta-plugins/commit/9dffbddcba7efd042b93f3e50cddf90b2a85a57e))
* where a credential is read from is the SDK's to say ([275c132](https://github.com/this-is-tobi/rta-plugins/commit/275c1323ad27322b950ac7ceaf6e3f97f975c42e))


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.20.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.5...plugins/s3/v0.20.6) (2026-12-27)


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.20.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.4...plugins/s3/v0.20.5) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.87.0 ([f236022](https://github.com/this-is-tobi/rta-plugins/commit/f2360227447e1a807f2dd056a682958a3e226d8a))

## [0.20.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.3...plugins/s3/v0.20.4) (2026-12-26)


### Bug Fixes

* **s3:** a call sent without a key is not told its credentials are valid ([a9f8054](https://github.com/this-is-tobi/rta-plugins/commit/a9f805418195159f1cd705459f507067d704c57d))


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.20.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.2...plugins/s3/v0.20.3) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.20.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.1...plugins/s3/v0.20.2) (2026-12-25)


### Bug Fixes

* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))
* **s3:** an object list cut at its limit no longer claims to be whole ([b16965b](https://github.com/this-is-tobi/rta-plugins/commit/b16965b53aef7d66f847b1b98f4762173a84a01e))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.20.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.20.0...plugins/s3/v0.20.1) (2026-12-24)


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.20.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.19.0...plugins/s3/v0.20.0) (2026-12-24)


### Features

* **s3:** a bucket opens from its list, and an object from the tree ([ba9ca0d](https://github.com/this-is-tobi/rta-plugins/commit/ba9ca0d59da440913468ccdde3539cf0005f963a))


### Bug Fixes

* **s3:** a page that ends on a key that is not text is shown ([034857b](https://github.com/this-is-tobi/rta-plugins/commit/034857bbc7eba0122594b490ce1bba3907fda21e))
* **s3:** a policy in a pipe is the document the bucket keeps ([ab0b9dd](https://github.com/this-is-tobi/rta-plugins/commit/ab0b9dd06f4b286bc6ea69f76e2bdbd458175f2e))
* **s3:** two objects at one place in the tree are said to be two ([25fdcac](https://github.com/this-is-tobi/rta-plugins/commit/25fdcac4756bb121e30dc96ca7e8d151c3c2c0f6))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.19.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.18.0...plugins/s3/v0.19.0) (2026-12-23)


### Features

* **s3:** an object and a policy are drawn in the colours of their language ([628c081](https://github.com/this-is-tobi/rta-plugins/commit/628c08108cbf2a415fc5b6fe0ca322bddb28576e))
* **s3:** an object that is a picture is shown as one ([fcd91ee](https://github.com/this-is-tobi/rta-plugins/commit/fcd91ee4f98f5e555263d9ff0bdbbbb0f580daee))
* **s3:** the detail of several buckets is one table, the ones to look at first ([da860f0](https://github.com/this-is-tobi/rta-plugins/commit/da860f0a67e0c645d5c0c9d43399461f2c0b2fb4))
* **s3:** the overview says how much a bucket holds, and leads with its newest write ([699b2dd](https://github.com/this-is-tobi/rta-plugins/commit/699b2dded35a4b0ec96b8d928f3432c356a64a2e))
* **s3:** the overview warns of a bucket nothing was written to for too long ([78cd8c5](https://github.com/this-is-tobi/rta-plugins/commit/78cd8c5c902f2dea5a8756c83c474b8cc4f7a770))


### Bug Fixes

* **s3:** a bucket read in part is not shown as the stalest ([8a298f2](https://github.com/this-is-tobi/rta-plugins/commit/8a298f20f5049fd94d6986848d0b0c28653936e9))
* **s3:** a setting a key may not read no longer makes the overview amber ([b3abd2f](https://github.com/this-is-tobi/rta-plugins/commit/b3abd2f6f27cca619c4d5fc79ac4b8a5b89d7a01))
* **s3:** the retention of a bucket says what becomes of old versions and unfinished uploads ([9995af1](https://github.com/this-is-tobi/rta-plugins/commit/9995af11b6dd2d14193e54076fa445cde59f098b))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.18.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.17.3...plugins/s3/v0.18.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **s3:** s3's address and tls settings are now url. Write `address: host:port` with `tls: true` as `url: https://host:port`, and `address: host:port` without it as `url: http://host:port`. A host with no port keeps meaning port 443 or 80. Delete the tls line. On the command line --address and --tls are now --url. No environment variable is renamed: neither setting was read from one, and RTA_S3_SECRET_KEY is unchanged.

### Features

* **s3:** connect through the SDK's Service ([5677feb](https://github.com/this-is-tobi/rta-plugins/commit/5677feba3a6cbda165a4f9c561091e3eeb2566d0))


### Bug Fixes

* **s3:** an address holding a password is refused without repeating it ([a2f7303](https://github.com/this-is-tobi/rta-plugins/commit/a2f7303369ce861be5f98a6c9817ff1733032943))


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.17.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.17.2...plugins/s3/v0.17.3) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.17.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.17.1...plugins/s3/v0.17.2) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.17.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.17.0...plugins/s3/v0.17.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.16.3...plugins/s3/v0.17.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.16.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.16.2...plugins/s3/v0.16.3) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.16.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.16.1...plugins/s3/v0.16.2) (2026-12-20)


### Bug Fixes

* **s3:** no write makes a key that opens with a quotation mark ([b44a277](https://github.com/this-is-tobi/rta-plugins/commit/b44a27706bc757c3e36c806c30230ed180159097))


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.16.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.16.0...plugins/s3/v0.16.1) (2026-12-19)


### Code Refactoring

* **s3:** a key's drawing is answered through plugin.Drawing ([675612e](https://github.com/this-is-tobi/rta-plugins/commit/675612e9a3d7afa5c488bc1611ab44ab93ec8143))


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.9...plugins/s3/v0.16.0) (2026-12-19)


### Features

* **s3:** a call on a key's drawing is handed the call on the key ([f383091](https://github.com/this-is-tobi/rta-plugins/commit/f38309105adf77a4a607c9febb106408101919fb))


### Bug Fixes

* **s3:** bucket and object lists hand each name over as it is ([20be5d2](https://github.com/this-is-tobi/rta-plugins/commit/20be5d2a29f9ace5fce28503263c0e52b335e206))
* **s3:** removing a key nothing is at says nothing was removed ([5a84326](https://github.com/this-is-tobi/rta-plugins/commit/5a84326235a75519af9c11b60c81a5a267910b50))


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.15.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.8...plugins/s3/v0.15.9) (2026-12-18)


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.15.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.7...plugins/s3/v0.15.8) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.15.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.6...plugins/s3/v0.15.7) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.15.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.5...plugins/s3/v0.15.6) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.15.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.4...plugins/s3/v0.15.5) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.15.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.3...plugins/s3/v0.15.4) (2026-11-28)


### Dependencies

* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.15.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.2...plugins/s3/v0.15.3) (2026-11-16)


### Dependencies

* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.15.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.1...plugins/s3/v0.15.2) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.15.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.15.0...plugins/s3/v0.15.1) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.14.5...plugins/s3/v0.15.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* **s3:** plugins.s3.presign.ttl is object.presign.ttl, and plugins.s3.limit is object.list.limit, object.tree.limit, bucket.download.limit or bucket.upload.limit.

### Features

* **s3:** a presign ttl and each listing's limit are their capability's own, on rta v0.60.0 ([c9f487e](https://github.com/this-is-tobi/rta-plugins/commit/c9f487e861987b700007ed737107ce103134b1b3))


### Bug Fixes

* a ca-file is said to replace this machine's trust store, as it does ([464d55f](https://github.com/this-is-tobi/rta-plugins/commit/464d55fd65c64e95a218f1d58a7ed83fa446e365))
* **keycloak,vault:** a forward that carries TLS is said as tunnel-tls, the spelling rta reads ([250e2ff](https://github.com/this-is-tobi/rta-plugins/commit/250e2ff53290e6248a369847c3935634cdb5f681))
* **qdrant,s3:** a plain call through a forward names the setting that turns tls on ([6d8c29d](https://github.com/this-is-tobi/rta-plugins/commit/6d8c29d86d0c712cc03ffc219e0d2088262e9917))
* **s3:** an object that is also a prefix is drawn as both, sized as itself ([603887a](https://github.com/this-is-tobi/rta-plugins/commit/603887a86af4da3345dd01e5371cdaeed3e7c8c4))


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))
* **deps:** update golang.org/x/crypto to v0.59.0 [security] ([a1d68d0](https://github.com/this-is-tobi/rta-plugins/commit/a1d68d0774b15808c7f92bc5e6859e082d643b5d))

## [0.14.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.14.4...plugins/s3/v0.14.5) (2026-11-07)


### Dependencies

* **deps:** update github.com/klauspost/compress to v1.20.2 [security] ([564f7fd](https://github.com/this-is-tobi/rta-plugins/commit/564f7fd7798978054efd8370f64bf929aea289f6))
* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.14.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.14.3...plugins/s3/v0.14.4) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.14.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.14.2...plugins/s3/v0.14.3) (2026-11-02)


### Dependencies

* **deps:** update go modules ([022d2b6](https://github.com/this-is-tobi/rta-plugins/commit/022d2b6d251f9d9799d03f76607c73051a9a1381))
* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.14.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.14.1...plugins/s3/v0.14.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.14.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.14.0...plugins/s3/v0.14.1) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.13.2...plugins/s3/v0.14.0) (2026-11-01)


### Features

* **s3:** an object's size and time and a bucket's creation carry their values ([9596064](https://github.com/this-is-tobi/rta-plugins/commit/95960647a8f59da10e1d225f616c5fb721300631))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.13.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.13.1...plugins/s3/v0.13.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.13.0...plugins/s3/v0.13.1) (2026-10-31)


### Bug Fixes

* a hint marks the placeholder it names, which rta 0.52 would otherwise quote ([68242e2](https://github.com/this-is-tobi/rta-plugins/commit/68242e26fb2e3c313fbbad64a907f4d86381dec6))


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.12.2...plugins/s3/v0.13.0) (2026-10-26)


### Features

* **s3:** a refusal of one input names it ([d527f8b](https://github.com/this-is-tobi/rta-plugins/commit/d527f8bb2cf4cae9ad72069bfd84ede93ead80d4))


### Bug Fixes

* **s3:** a refusal names the bucket that is wrong, the destination's and a missing one's ([ac51e8c](https://github.com/this-is-tobi/rta-plugins/commit/ac51e8c1a1e37f405a18c10f71de1f119b9d0e6b))


### Code Refactoring

* the plugins read their path inputs with the SDK's plugin.PathInput ([02145de](https://github.com/this-is-tobi/rta-plugins/commit/02145de2e57deab7bc3ea2d22fa1f18796eeddcf))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.12.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.12.1...plugins/s3/v0.12.2) (2026-10-26)


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.12.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.12.0...plugins/s3/v0.12.1) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.11.1...plugins/s3/v0.12.0) (2026-10-19)


### Features

* **s3:** complete the buckets of a list as they are typed ([50f8c76](https://github.com/this-is-tobi/rta-plugins/commit/50f8c760ee6150809883621265139a8321108028))


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.11.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.11.0...plugins/s3/v0.11.1) (2026-10-19)


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.10.0...plugins/s3/v0.11.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **s3:** the overview and the bucket list read a list of buckets, a row each

### Features

* **s3:** the overview and the bucket list read a list of buckets, a row each ([122dd35](https://github.com/this-is-tobi/rta-plugins/commit/122dd35a0745dc1cc9682d09b1e18711355937e6))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.9.0...plugins/s3/v0.10.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **s3:** the overview of a bucket shows what it holds and keeps, and leads with a verdict

### Features

* **s3:** the overview of a bucket shows what it holds and keeps, and leads with a verdict ([ab81de6](https://github.com/this-is-tobi/rta-plugins/commit/ab81de646cb1bb276e368631bf3e822133973838))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.8.0...plugins/s3/v0.9.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **s3:** a service that does not answer is s3.timeout, and the overview waits ten seconds

### Bug Fixes

* **s3:** a service that does not answer is s3.timeout, and the overview waits ten seconds ([789f6db](https://github.com/this-is-tobi/rta-plugins/commit/789f6db67d308e494babce55b9f06b746b39d638))


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.7.1...plugins/s3/v0.8.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **s3:** the service's host:port is `address`, as in redis, not `endpoint`

### Bug Fixes

* **s3:** an empty object or bucket listing says what it is ([1bd572f](https://github.com/this-is-tobi/rta-plugins/commit/1bd572f4608f97ee793fcfaf964a31f7d08d1203))
* **s3:** the service's host:port is `address`, as in redis, not `endpoint` ([1ded7fe](https://github.com/this-is-tobi/rta-plugins/commit/1ded7fee5c841e8bb6510d1f23a53c3d2fbb83f8))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.7.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.7.0...plugins/s3/v0.7.1) (2026-10-17)


### Bug Fixes

* **s3:** a prefix fence holds the overview of a bucket to the prefix ([3dddff0](https://github.com/this-is-tobi/rta-plugins/commit/3dddff0509df2eaad8296b7ca7d8154e576f229c))
* **s3:** no listing asks the server for object owners ([cd02b32](https://github.com/this-is-tobi/rta-plugins/commit/cd02b324be0050e4773b6a9614940f914bce3a72))
* **s3:** the bucket table has a region column only when a bucket reports one ([bd23f7d](https://github.com/this-is-tobi/rta-plugins/commit/bd23f7dc4b7068d0581c3ac2bf0a5dae846f7677))
* **s3:** the overview says ago once in the created and newest rows ([eb6275d](https://github.com/this-is-tobi/rta-plugins/commit/eb6275da193512fe62873b1384ff227caef3e520))
* **s3:** the overview stops at its budget and says what a partial count is ([ae29a8e](https://github.com/this-is-tobi/rta-plugins/commit/ae29a8ef73b2cf407c6fab0b576877cd62230e2e))


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.6.6...plugins/s3/v0.7.0) (2026-10-16)


### Features

* **s3:** the overview of a bucket says what the bucket is and holds ([1d0e155](https://github.com/this-is-tobi/rta-plugins/commit/1d0e155ad9e6245bbe7703be70461f4a3fcb4801))


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.6.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.6.5...plugins/s3/v0.6.6) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.6.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.6.4...plugins/s3/v0.6.5) (2026-10-15)


### Bug Fixes

* **s3:** a refused connection names the setting to change and the port ([d87d289](https://github.com/this-is-tobi/rta-plugins/commit/d87d28945f0566212a66a47cf0c8200e4d19a4dc))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.6.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.6.3...plugins/s3/v0.6.4) (2026-10-14)


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.6.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.6.2...plugins/s3/v0.6.3) (2026-10-13)


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.6.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.6.1...plugins/s3/v0.6.2) (2026-10-12)


### Bug Fixes

* **s3:** a malformed bucket name is reported as the argument, not a connection failure ([75993f9](https://github.com/this-is-tobi/rta-plugins/commit/75993f9e98069de8612727d95a6dbec64fa9ff86))


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.6.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.6.0...plugins/s3/v0.6.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.5.2...plugins/s3/v0.6.0) (2026-10-06)


### ⚠ BREAKING CHANGES

* **s3:** the ttl of s3.object.presign and the presign.ttl config key are written with a unit (15m, 2h, 1d); a bare number such as 900 is refused instead of read as seconds.

### Features

* **s3:** an agent reads a short text for the bucket-bound objects, and presign's ttl is a duration ([9ad700d](https://github.com/this-is-tobi/rta-plugins/commit/9ad700d7df89df7407b5bb99511beed6791daa6e))
* **s3:** search words, examples and the short flags a listing is typed with ([5023e86](https://github.com/this-is-tobi/rta-plugins/commit/5023e86602b142f6d90c93dd50e1d5a48324756c))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.5.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.5.1...plugins/s3/v0.5.2) (2026-10-05)


### Code Refactoring

* **s3:** the unix-tagged tests are plain tests, and a key is its path with no slash conversion ([0a98a96](https://github.com/this-is-tobi/rta-plugins/commit/0a98a963f2042e65f226bc6db206b727052d96a9))


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.5.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.5.0...plugins/s3/v0.5.1) (2026-10-04)


### Bug Fixes

* **s3:** a bucket with no policy is told what that does not mean ([c4d18eb](https://github.com/this-is-tobi/rta-plugins/commit/c4d18ebf099800939147a7340e9ae12ba6c25ebb))
* **s3:** a bulk download or upload keeps the library's retries ([a99754c](https://github.com/this-is-tobi/rta-plugins/commit/a99754c92b83828524a9cdb3644c713f9cb4ed75))
* **s3:** a certificate macOS refuses for its length names the rule and its fix ([78f519a](https://github.com/this-is-tobi/rta-plugins/commit/78f519a84d4e84713c05d510b5bf750241eb7037))
* **s3:** a certificate the server presented and nothing accepts names the profile ([53d413f](https://github.com/this-is-tobi/rta-plugins/commit/53d413f390815febc5002e5652077adc6814780c))
* **s3:** a listing that stopped names the argument that continues it ([a9d3427](https://github.com/this-is-tobi/rta-plugins/commit/a9d342738799dfc2b96dccd5bb317c8d0e3b1d03))
* **s3:** a missing object is named by the call when the server's answer leaves it out ([8193137](https://github.com/this-is-tobi/rta-plugins/commit/81931375cb1ae29d9c12bb6f217fd5ad5ad911bd))
* **s3:** a name that does not draw as itself is shown quoted, never cleaned into another ([a5ff25d](https://github.com/this-is-tobi/rta-plugins/commit/a5ff25de396650b89ffbefb66299142939597978))
* **s3:** a refusal the server gave names the profile, and the listing it offers reaches that server ([153375f](https://github.com/this-is-tobi/rta-plugins/commit/153375f873802536b015a0882e075018637dcfc4))
* **s3:** content-type says what a value is stored as, not only what a file would be ([bc3157d](https://github.com/this-is-tobi/rta-plugins/commit/bc3157d87dc4832ea9c7c1f800f5441d9447d43f))
* **s3:** fsReason shows a path as a name through any wrapping of the error ([ff3efb4](https://github.com/this-is-tobi/rta-plugins/commit/ff3efb47ec7e3142d280f172d28ffc37218a2c92))
* **s3:** rejected credentials say where the secret comes from, not to set it ([c3d3963](https://github.com/this-is-tobi/rta-plugins/commit/c3d3963504b373e48bcd576e1310b9139c820851))
* **s3:** s3.object.get stops telling an agent about the file a person can write to ([6ebfdb1](https://github.com/this-is-tobi/rta-plugins/commit/6ebfdb19452c9040569ced39385bb290235b4708))
* **s3:** the overview names the profile, not the end of its forward ([ebed386](https://github.com/this-is-tobi/rta-plugins/commit/ebed38674a38e86472aa84299d7fb5dfdcae72ad))
* **s3:** the tools that act in the operator's bucket say so, since no caller can name it ([6fb946c](https://github.com/this-is-tobi/rta-plugins/commit/6fb946ca8e2ca64b5c8cc3211dec4c6ce8af69ea))


### Performance Improvements

* **s3:** a call is one attempt, so a down endpoint answers at once, not three seconds late ([eb45633](https://github.com/this-is-tobi/rta-plugins/commit/eb45633191bbac368d5f844dff9e908154d3593c))


### Code Refactoring

* **s3:** name the profile, its forward and a certificate's names with the SDK's helpers ([e317cdf](https://github.com/this-is-tobi/rta-plugins/commit/e317cdf0a76baa858095a82f7cc6abafd7266b4f))
* **s3:** the refusal for a forward's certificate comes from the SDK ([42341e9](https://github.com/this-is-tobi/rta-plugins/commit/42341e978d200389e65c488e2e0cf3da8044994a))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.4.3...plugins/s3/v0.5.0) (2026-10-03)


### Features

* **s3:** tls-server-name checks a forwarded server's certificate for its own name ([0e4099e](https://github.com/this-is-tobi/rta-plugins/commit/0e4099e7e17a6429cbc38c5bbf59a472559c80b6))


### Bug Fixes

* **s3:** a certificate is read before the dial, whatever names the certificate holds ([48afa8d](https://github.com/this-is-tobi/rta-plugins/commit/48afa8ddc6ff45504e7e5b16f405f19de1583c26))
* **s3:** a connection failure is read by rta's SDK, a revoked certificate never as untrusted ([5d80ec0](https://github.com/this-is-tobi/rta-plugins/commit/5d80ec066e0a28f5ac094c5347212390cd354cf0))
* **s3:** ca-file resolves a leading ~, as the other paths do ([dbe3fa0](https://github.com/this-is-tobi/rta-plugins/commit/dbe3fa0cc660c12daacc9147c248dbfc97c23209))
* **s3:** plain HTTP to a server that speaks only HTTPS is named as the scheme to change ([c448ae2](https://github.com/this-is-tobi/rta-plugins/commit/c448ae26ae0fb9909c1ce9f1f7367cbe2878743c))
* **s3:** the removal a taken destination offers reaches the server the copy reached ([bea142e](https://github.com/this-is-tobi/rta-plugins/commit/bea142ef1df6d4993ef2332bd59a580f461f82db))


### Code Refactoring

* **s3:** hints name settings, the explain page and a DNS lookup in the SDK's words ([38a5de6](https://github.com/this-is-tobi/rta-plugins/commit/38a5de64e160503123968c7e2c48b8a2e9c9b06e))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.4.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.4.2...plugins/s3/v0.4.3) (2026-09-29)


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.4.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.4.1...plugins/s3/v0.4.2) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.4.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.4.0...plugins/s3/v0.4.1) (2026-09-28)


### Bug Fixes

* **s3:** a ca-file that cannot be used says what it must hold, named as its reader sets it ([620a17e](https://github.com/this-is-tobi/rta-plugins/commit/620a17ecb0a1348e6f2242b3d05f63d5549fac31))
* **s3:** a name DNS cannot resolve is named alone, without the port beside it ([a507954](https://github.com/this-is-tobi/rta-plugins/commit/a5079540866abc3c8f089ac81a945a8965726b5e))
* **s3:** an untrusted certificate is answered with the CA to trust, never with TLS off ([d5de116](https://github.com/this-is-tobi/rta-plugins/commit/d5de116d03e39396f2847e74befe0764c96e9bb8))


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.16...plugins/s3/v0.4.0) (2026-09-28)


### ⚠ BREAKING CHANGES

* **s3:** s3.object.set with --file naming standard input, as /dev/stdin or as descriptor 0 under /dev/fd or /proc, is refused as s3.file.stdin, where it stored an empty object.
* **s3:** a copy or rename grant naming only the source key, or a prefix holding it, no longer authorizes writing the object under a key the grant does not cover.

### Bug Fixes

* **s3:** a copy or rename grant has to cover the key it writes as well as the one it reads ([b448fa8](https://github.com/this-is-tobi/rta-plugins/commit/b448fa83b427ac0e7c5a41f9289966a19b1b20fc))
* **s3:** a message names capabilities and inputs the way its reader's surface gives them ([fce1b7b](https://github.com/this-is-tobi/rta-plugins/commit/fce1b7bd83bc8eb7309535e1b78712ae7d263344))
* **s3:** a missing object points at the listing with its bucket as the flag the CLI takes ([130eaa4](https://github.com/this-is-tobi/rta-plugins/commit/130eaa4775d116bfc57603333fd209f3886ccb84))
* **s3:** a name DNS cannot resolve is reported as that, not as nothing listening ([b6b41f2](https://github.com/this-is-tobi/rta-plugins/commit/b6b41f28d0152f85cfa5a826a0587ed024e90ad6))
* **s3:** copy, rename and set name their inputs without a flag, and s3 carries the spelling guard ([c41f7e2](https://github.com/this-is-tobi/rta-plugins/commit/c41f7e2d61356e138362d02a8548464f3980999c))
* **s3:** object set --dry-run says a stream's size is unknown rather than 0 B ([2b886ab](https://github.com/this-is-tobi/rta-plugins/commit/2b886aba4c0048c1e1a00375d6fbf4c5b393870c))
* **s3:** object set --file streams a pipe or a device rather than failing to seek it ([e52dbd8](https://github.com/this-is-tobi/rta-plugins/commit/e52dbd8300935ce263c968ba07927a861cf8485f))
* **s3:** object set refuses --file naming standard input rather than storing an empty object ([7c15e1e](https://github.com/this-is-tobi/rta-plugins/commit/7c15e1e1d9bc9c82515004d76490b5b962cc4f36))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.3.16](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.15...plugins/s3/v0.3.16) (2026-09-27)


### Bug Fixes

* **s3:** a transfer refused at one file, object or symlink counts it in the singular ([1e63adf](https://github.com/this-is-tobi/rta-plugins/commit/1e63adfb8f369f892d9320fe0af2d5a4cc49f2e6))
* **s3:** a tree over one object counts it as "1 object" ([d814043](https://github.com/this-is-tobi/rta-plugins/commit/d81404310ace3143713afffd579e37882c2f9323))
* **s3:** an object that is not text is dumped rather than printed as stray letters ([caebb55](https://github.com/this-is-tobi/rta-plugins/commit/caebb5505562a3e889f14e5afa5f2d6179c8b56a))
* **s3:** an unsafe-entry refusal counts every entry it refused, and one as one ([3e7a2c7](https://github.com/this-is-tobi/rta-plugins/commit/3e7a2c77c46c2cd0c44ccb62ae8c417d9d65f025))
* **s3:** object get --out and object set receipts give the size in units, one byte included ([a78a62f](https://github.com/this-is-tobi/rta-plugins/commit/a78a62f1d77a5548f202753b86832349cd366439))


### Code Refactoring

* **s3:** each byte count reaches format.Bytes as the integer it arrives as ([6eda8e2](https://github.com/this-is-tobi/rta-plugins/commit/6eda8e2ca15d06ef3d48c0b5638aaaa77f196ac0))


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.3.15](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.14...plugins/s3/v0.3.15) (2026-09-26)


### Code Refactoring

* **s3:** take the tilde rule from the SDK rather than keeping a copy ([c145d00](https://github.com/this-is-tobi/rta-plugins/commit/c145d004fcfed1345204a9b0d3c0869db1904241))


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.3.14](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.13...plugins/s3/v0.3.14) (2026-09-22)


### Bug Fixes

* **s3:** a one-file upload said "would upload 1 files" ([5e307a1](https://github.com/this-is-tobi/rta-plugins/commit/5e307a1b4eafc460d789d36f66cb350de5048bba))


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.3.13](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.12...plugins/s3/v0.3.13) (2026-09-21)


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.3.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.11...plugins/s3/v0.3.12) (2026-09-20)


### Bug Fixes

* **s3:** a download that could not be closed says so instead of reporting success ([7fbcf8b](https://github.com/this-is-tobi/rta-plugins/commit/7fbcf8bf608e45ea450f20ac5f73bbc8b48223db))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.3.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.10...plugins/s3/v0.3.11) (2026-09-19)


### Bug Fixes

* **s3:** a cancelled or early-stopped call no longer runs on for nobody ([c147fd6](https://github.com/this-is-tobi/rta-plugins/commit/c147fd639f8dc331a9e0a25e0feb200d166fe165))


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.3.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.9...plugins/s3/v0.3.10) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.3.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.8...plugins/s3/v0.3.9) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.3.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.7...plugins/s3/v0.3.8) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## [0.3.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.6...plugins/s3/v0.3.7) (2026-09-13)


### Dependencies

* every plugin builds against rta v0.18.0 ([bc1a072](https://github.com/this-is-tobi/rta-plugins/commit/bc1a0726f923dea40b71355ffabb5395eef9f827))

## [0.3.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.5...plugins/s3/v0.3.6) (2026-09-11)


### Dependencies

* every plugin builds against rta v0.17.0 ([0280b69](https://github.com/this-is-tobi/rta-plugins/commit/0280b699951f4b1c85a5c125f8c01789a65062a5))

## [0.3.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.4...plugins/s3/v0.3.5) (2026-09-09)


### Dependencies

* every plugin builds against rta v0.16.0 ([587bb90](https://github.com/this-is-tobi/rta-plugins/commit/587bb9059aa623bab8a88a9b5556f0c6f5320037))

## [0.3.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.3...plugins/s3/v0.3.4) (2026-09-08)


### Bug Fixes

* **s3:** bind the source bucket on every key-scoped capability ([d4af73a](https://github.com/this-is-tobi/rta-plugins/commit/d4af73af4ff9b79974401c0a2c904706716c457c))


### Dependencies

* every plugin builds against rta v0.15.0 ([a8203b7](https://github.com/this-is-tobi/rta-plugins/commit/a8203b7c0377c3c9440dd1940a34d74679840270))

## [0.3.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.2...plugins/s3/v0.3.3) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.14.0 ([4165a34](https://github.com/this-is-tobi/rta-plugins/commit/4165a3402bcbcbb4065a292d74942ebaa96950b2))

## [0.3.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.1...plugins/s3/v0.3.2) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.13.0 ([5b90f0f](https://github.com/this-is-tobi/rta-plugins/commit/5b90f0fa7f7ab18769820df68d51cee0041fe3cd))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.3.0...plugins/s3/v0.3.1) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.12.0 ([887d933](https://github.com/this-is-tobi/rta-plugins/commit/887d933329fad6206abdcd576ebe509915c46931))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.2.1...plugins/s3/v0.3.0) (2026-09-06)


### Features

* what moves a whole store, or mints an identity, is declared for the person at the terminal ([858d399](https://github.com/this-is-tobi/rta-plugins/commit/858d3998105b6799a534522daf3114bc0c80126d))


### Dependencies

* every plugin builds against rta v0.11.0 ([e2a63c9](https://github.com/this-is-tobi/rta-plugins/commit/e2a63c9e32dfa8f8a969ea47ee77a8a5540af691))

## [0.2.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.2.0...plugins/s3/v0.2.1) (2026-09-05)


### Dependencies

* every plugin builds against rta v0.10.0 ([f3dd4b3](https://github.com/this-is-tobi/rta-plugins/commit/f3dd4b32fe9ac781906511658718d80329192f07))
* every plugin builds against rta v0.9.0 ([55d5047](https://github.com/this-is-tobi/rta-plugins/commit/55d504748e26a08aa25bcb300d90a136fbab7395))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/s3/v0.1.0...plugins/s3/v0.2.0) (2026-09-05)


### Features

* every preference an operator would set once is a config key ([a9f77b0](https://github.com/this-is-tobi/rta-plugins/commit/a9f77b0cd0f77ed080809d576e9a09027a0913ec))
* the scope a call works in is a flag a profile can carry ([763fe58](https://github.com/this-is-tobi/rta-plugins/commit/763fe58bdcacfd3a677e491af99c8c42ef2a5d3f))


### Dependencies

* every plugin builds against rta at its own name ([cc611ce](https://github.com/this-is-tobi/rta-plugins/commit/cc611ce000918ec4309ee33cfc6e4ee8315c69cd))

## 0.1.0 (2026-09-04)


### Dependencies

* the plugins become modules of this repository, pinned to rta v0.6.0 ([0428e9d](https://github.com/this-is-tobi/rta-plugins/commit/0428e9d8fda18d74bc1e76ecf1ffb5d5469d853c))
