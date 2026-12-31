# Changelog

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.11.1...plugins/gitlab/v0.12.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.11.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.11.0...plugins/gitlab/v0.11.1) (2026-12-30)


### Bug Fixes

* **gitlab:** an address of a release that may hold a credential is hidden whole ([65471ee](https://github.com/this-is-tobi/rta-plugins/commit/65471ee71ce27d91d8bffa58bf34cc5fcbc288b5))


### Performance Improvements

* **gitlab:** the overview asks for everything at the same time ([b4edf5c](https://github.com/this-is-tobi/rta-plugins/commit/b4edf5c6f24dae1c1e46d759f74aa8eb58f2a366))


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.10.0...plugins/gitlab/v0.11.0) (2026-12-30)


### Features

* **github,gitlab:** the overview of a repository names its latest release ([40831ea](https://github.com/this-is-tobi/rta-plugins/commit/40831ea938a3beb4b30f1c6a0163a1261ae827ec))


### Bug Fixes

* **github,gitlab:** an overview read signed out says to sign in ([f794d2d](https://github.com/this-is-tobi/rta-plugins/commit/f794d2d0494cd0b2f640512949c1b14b6a4048ad))


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.9.7...plugins/gitlab/v0.10.0) (2026-12-30)


### Features

* **github,gitlab:** enter on a repository opens its overview ([d18656e](https://github.com/this-is-tobi/rta-plugins/commit/d18656ef24465a417d85ac8105f6e68906f91dcf))
* **gitlab:** a release has a page, and enter in the list opens it ([cb8fd97](https://github.com/this-is-tobi/rta-plugins/commit/cb8fd97f60dae4625e57e8e5e7630eeb4c6e3e31))
* **gitlab:** the overview lists the project's open merge requests ([15d65d7](https://github.com/this-is-tobi/rta-plugins/commit/15d65d785c438f1b3a77f9a844e872ae7d230438))


### Bug Fixes

* **gitlab:** a fork's pipeline is read in the fork's project ([d4ed2d3](https://github.com/this-is-tobi/rta-plugins/commit/d4ed2d35ad9f27080840f437a0232f460eda902c))
* **gitlab:** a merged or closed merge request says when and by whom ([9fac235](https://github.com/this-is-tobi/rta-plugins/commit/9fac2356701069ce8e18b22fe127619f8bb3e35a))
* **gitlab:** the token of a web login is taken as any other is ([50101b4](https://github.com/this-is-tobi/rta-plugins/commit/50101b49ecd17b9f19e7ec293397e07cbd1768e8))


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.9.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.9.6...plugins/gitlab/v0.9.7) (2026-12-29)


### Bug Fixes

* **gitlab:** the merge status of a closed merge request is empty ([5c5d77a](https://github.com/this-is-tobi/rta-plugins/commit/5c5d77adc398a63d953fcf9a242785762b5c7abd))


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.9.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.9.5...plugins/gitlab/v0.9.6) (2026-12-29)


### Bug Fixes

* **gitlab:** a group named as a step and a project named as a folder are refused ([0fcb6c2](https://github.com/this-is-tobi/rta-plugins/commit/0fcb6c203fe44ab71211a500ca47554c9ac6d258))
* **gitlab:** the last lines of a job's log are its last, however long it is ([d719584](https://github.com/this-is-tobi/rta-plugins/commit/d719584e161379d05eab5e4e03db132b046e4ee1))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.9.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.9.4...plugins/gitlab/v0.9.5) (2026-12-28)


### Code Refactoring

* where a credential is read from is the SDK's to say ([275c132](https://github.com/this-is-tobi/rta-plugins/commit/275c1323ad27322b950ac7ceaf6e3f97f975c42e))


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.9.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.9.3...plugins/gitlab/v0.9.4) (2026-12-27)


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.9.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.9.2...plugins/gitlab/v0.9.3) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.87.0 ([f236022](https://github.com/this-is-tobi/rta-plugins/commit/f2360227447e1a807f2dd056a682958a3e226d8a))

## [0.9.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.9.1...plugins/gitlab/v0.9.2) (2026-12-26)


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.9.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.9.0...plugins/gitlab/v0.9.1) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.8.2...plugins/gitlab/v0.9.0) (2026-12-25)


### Features

* **gitlab:** a pipeline or a job is run again without leaving its list ([dd84df8](https://github.com/this-is-tobi/rta-plugins/commit/dd84df87dd09a743ca4a1e6a86191b12233fa12c))


### Bug Fixes

* **gitlab:** a list cut at its limit no longer claims to be whole ([673fb57](https://github.com/this-is-tobi/rta-plugins/commit/673fb57474214e1e4439395d39e969fddf35f6ce))
* **gitlab:** a pipeline under way is no longer drawn as one that is finished ([f2402da](https://github.com/this-is-tobi/rta-plugins/commit/f2402da321d2aafde75a15db72b06dfd09afd07c))
* **gitlab:** the overview names the merge request list as it is called ([88df871](https://github.com/this-is-tobi/rta-plugins/commit/88df8713fcd07686401bd33854c64512f95f0b26))
* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.8.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.8.1...plugins/gitlab/v0.8.2) (2026-12-24)


### Bug Fixes

* **gitlab:** a list hands its titles and labels over whole ([f232fec](https://github.com/this-is-tobi/rta-plugins/commit/f232fec9dc6da747f72b32fcab9d979cabffdde9))

## [0.8.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.8.0...plugins/gitlab/v0.8.1) (2026-12-24)


### Code Refactoring

* **gitlab:** the form of the address and the CA of a proxy are declared ([1930240](https://github.com/this-is-tobi/rta-plugins/commit/19302406804a496f0e3ebeda5e80e373af547eb9))


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.7.0...plugins/gitlab/v0.8.0) (2026-12-24)


### Features

* **gitlab:** an overview with no token and no project says what fills it in ([76fa868](https://github.com/this-is-tobi/rta-plugins/commit/76fa868f4728625fa2dbdbef935393985aeba765))
* **gitlab:** run a pipeline or a job again, or cancel a pipeline, from where it is listed ([37d77ef](https://github.com/this-is-tobi/rta-plugins/commit/37d77ef2993d7cee88b62b0ebd819e2e9596ba76))


### Bug Fixes

* **gitlab:** a cancel or a retry with nothing to do no longer answers as done ([4a345f9](https://github.com/this-is-tobi/rta-plugins/commit/4a345f94d016626283bc7c1259d245e68720da70))
* **gitlab:** a job that cannot be run again says why, and a limited write says until when ([0368e3b](https://github.com/this-is-tobi/rta-plugins/commit/0368e3b7314f6b85700823542ea6890b797cc6ce))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.6.0...plugins/gitlab/v0.7.0) (2026-12-23)


### Features

* **gitlab:** a job's log is drawn by how bad its lines are ([4841162](https://github.com/this-is-tobi/rta-plugins/commit/4841162c76e42f95dd79a1759d935dc5afbbbc27))
* **gitlab:** a listing says how long ago ([ee08bd1](https://github.com/this-is-tobi/rta-plugins/commit/ee08bd1e4a907b61270381314ffa107211569974))
* **gitlab:** a red branch says since when and at which commit it broke ([83861bf](https://github.com/this-is-tobi/rta-plugins/commit/83861bf86a50b098ab3bc33583a136c9f241744c))
* **gitlab:** the L key on a job opens its log ([8c43186](https://github.com/this-is-tobi/rta-plugins/commit/8c43186575f7a45943b30a50f3410ba0035b750b))
* **gitlab:** the overview is a short tile, its lists behind detail ([fa51a4b](https://github.com/this-is-tobi/rta-plugins/commit/fa51a4bb92410583f63d91196ddf19a87d4480e7))
* **gitlab:** the overview lists the merge requests you opened ([473165f](https://github.com/this-is-tobi/rta-plugins/commit/473165fc71eba6a60d4e961447ea910eae973afd))


### Bug Fixes

* **gitlab:** a job that was skipped, canceled or waits to be wanted is not a warning ([502de16](https://github.com/this-is-tobi/rta-plugins/commit/502de16ea6c199955c179efd3f4940c9b8d06b01))
* **gitlab:** a page is coloured by what is wrong, not by how a title begins ([fb164c5](https://github.com/this-is-tobi/rta-plugins/commit/fb164c502b179c342d522107caede7278cbbd4c5))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.5.1...plugins/gitlab/v0.6.0) (2026-12-23)


### Features

* **gitlab:** a profile can read the CA for each call from where it is kept ([fb22db7](https://github.com/this-is-tobi/rta-plugins/commit/fb22db71f13a3b32e7fd9be3fd7630d74e14793c))


### Bug Fixes

* **gitlab:** a proxy that wants a password is not read as GitLab ([8136f07](https://github.com/this-is-tobi/rta-plugins/commit/8136f07b716fcb0f7bd217c1e5e2ca5386724255))


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.5.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.5.0...plugins/gitlab/v0.5.1) (2026-12-23)


### Bug Fixes

* **gitlab:** say what is wrong with a proxy or a url in the SDK's words ([1243329](https://github.com/this-is-tobi/rta-plugins/commit/1243329d831bc91e68fb4bab93949d7bd4402ecc))


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.4.0...plugins/gitlab/v0.5.0) (2026-12-22)


### Features

* **gitlab:** head a row by its title, its ref or its job, not by its number ([b580b32](https://github.com/this-is-tobi/rta-plugins/commit/b580b32e5aa6446f80ea21d624020781ebbfb2a7))


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.3.0...plugins/gitlab/v0.4.0) (2026-12-22)


### ⚠ BREAKING CHANGES

* **gitlab:** a url holding a user, a password, a query or a fragment is refused, and so is ca-file beside an http:// url that no https:// proxy leads to, where no certificate is checked. An https:// proxy beside an https:// url and ca-file is refused before the call is made, a proxy that same CA vouches for included: Go would check the proxy with the settings meant for GitLab. An http:// proxy carries the call with its TLS end to end, and NO_PROXY naming GitLab's host goes without one.

### Features

* **gitlab:** connect through the SDK's Service, and through a forward ([258ca0d](https://github.com/this-is-tobi/rta-plugins/commit/258ca0d3644ff4dd0d74eff766db61034d5468ec))


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.2.4...plugins/gitlab/v0.3.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.2.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.2.3...plugins/gitlab/v0.2.4) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.2.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.2.2...plugins/gitlab/v0.2.3) (2026-12-20)


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.2.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.2.1...plugins/gitlab/v0.2.2) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.2.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.2.0...plugins/gitlab/v0.2.1) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.1.1...plugins/gitlab/v0.2.0) (2026-12-18)


### Features

* **gitlab:** a read inside a clone reads that clone's project ([792ed4f](https://github.com/this-is-tobi/rta-plugins/commit/792ed4ffd5915c2acf016b2e51489108fe1cd6d5))
* **gitlab:** issue.show, and enter on a list opens the row's own page ([95acb2d](https://github.com/this-is-tobi/rta-plugins/commit/95acb2d7d475a66a8a245f53f484458041311201))
* **gitlab:** the overview is the morning page, each list opening its rows ([b72109b](https://github.com/this-is-tobi/rta-plugins/commit/b72109b9b06cd78ab8873be318198b2aea9e3a5d))


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.1.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/gitlab/v0.1.0...plugins/gitlab/v0.1.1) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## 0.1.0 (2026-12-15)


### Features

* **gitlab:** pipeline jobs, job logs behind a grant, releases and mr approvals ([6509fb1](https://github.com/this-is-tobi/rta-plugins/commit/6509fb19dc553e69d1f0d23c42eefa350d4ab886))
* **gitlab:** projects, issues, merge requests with their pipelines, and ci pipelines ([2a81cee](https://github.com/this-is-tobi/rta-plugins/commit/2a81ceea5087c97eea0e9a20c97b48677b564312))
* **gitlab:** retry and cancel pipelines and retry jobs behind a grant naming the project ([869e3f7](https://github.com/this-is-tobi/rta-plugins/commit/869e3f700aacf26eac826e12d9b5d028545f20b7))


### Bug Fixes

* **gitlab:** lint findings ([a381b57](https://github.com/this-is-tobi/rta-plugins/commit/a381b57afeb416f41322ff2b3be5ed49c04d15dc))


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))
