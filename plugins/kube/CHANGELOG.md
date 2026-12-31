# Changelog

## [0.25.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.24.1...plugins/kube/v0.25.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* a plugin needs rta v0.98.0 or later. An older one says so when it is asked to install or upgrade one, and keeps the build it has.

### Dependencies

* every plugin builds against rta v0.98.0 ([7b39adb](https://github.com/this-is-tobi/rta-plugins/commit/7b39adb512d70fe844f935440ef5a52899c81f04))

## [0.24.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.24.0...plugins/kube/v0.24.1) (2026-12-30)


### Bug Fixes

* **kube:** an agent is not given the value of a manifest that was refused ([85a994c](https://github.com/this-is-tobi/rta-plugins/commit/85a994c18ad2a68a9a2c49109c954caaf7427914))
* **kube:** the target of a redirect is shown without its query ([3e07683](https://github.com/this-is-tobi/rta-plugins/commit/3e076835a37908f6b1d4915fa12b6952f085ee71))


### Dependencies

* every plugin builds against rta v0.95.0 ([389ed1e](https://github.com/this-is-tobi/rta-plugins/commit/389ed1e9d3e3817fcdb78fe607e224e5582a7c3a))

## [0.24.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.23.0...plugins/kube/v0.24.0) (2026-12-30)


### Features

* **kube:** one service in detail, and whether it reaches pods that are ready ([7aedde7](https://github.com/this-is-tobi/rta-plugins/commit/7aedde7de5b8f72dafc846d14125e936a8c499a2))
* **kube:** one volume claim in detail, who uses it, how full it is and why it is not bound ([d1d9af2](https://github.com/this-is-tobi/rta-plugins/commit/d1d9af2b17905f51fc8d535eb0f46780b5b85595))
* **kube:** the list of ingresses has the HTTPRoutes of the Gateway API ([23494cf](https://github.com/this-is-tobi/rta-plugins/commit/23494cfed238bdf6b80f5de9574ae072b35e5003))


### Bug Fixes

* **kube:** a load balancer reached at external IPs is not called pending ([aaf2786](https://github.com/this-is-tobi/rta-plugins/commit/aaf2786cb30be58b319a14eacd24821ac691a165))
* **kube:** the lists say what naming no namespace reads under a fence ([7a76428](https://github.com/this-is-tobi/rta-plugins/commit/7a76428d2b8a48714ea7ca8d663752d9a5158073))


### Dependencies

* every plugin builds against rta v0.94.0 ([6bb30be](https://github.com/this-is-tobi/rta-plugins/commit/6bb30beeb07078ae66d7004189a58e77c4cd7624))

## [0.23.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.22.0...plugins/kube/v0.23.0) (2026-12-30)


### Features

* **kube:** enter on a pod of the overview opens it ([81fca3f](https://github.com/this-is-tobi/rta-plugins/commit/81fca3f0db4afd7560907a2c87bc0b1aa58689f9))
* **kube:** one node in detail, and what it has left to give ([70a19d9](https://github.com/this-is-tobi/rta-plugins/commit/70a19d9a965eeea78909868cb5dc398f282458bf))
* **kube:** one workload in detail, and why it is not well ([b4f9126](https://github.com/this-is-tobi/rta-plugins/commit/b4f91263f71ea9a502fb86f7a2cb2f04ba08c68a))


### Bug Fixes

* **kube,cnpg,docker,terraform:** a program left running does not hold the answer ([ce207e6](https://github.com/this-is-tobi/rta-plugins/commit/ce207e63c6fa031beedae50835440b8334b26c87))


### Dependencies

* every plugin builds against rta v0.93.0 ([485f41e](https://github.com/this-is-tobi/rta-plugins/commit/485f41e88e6f8d488fbadd6a4e79744a8838cde6))

## [0.22.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.21.0...plugins/kube/v0.22.0) (2026-12-29)


### ⚠ BREAKING CHANGES

* **kube:** kube.deployment.list is gone. `rta kube workload list --kind deployment` answers in its place. A grant, a role, a dashboard tile or a `rta kube serviceaccount provision --grant` that names kube.deployment.list has to name kube.workload.list, which may also read the StatefulSets, DaemonSets, Jobs and CronJobs.

### Features

* **kube:** one list for the workloads, without kube.deployment.list ([59b688e](https://github.com/this-is-tobi/rta-plugins/commit/59b688e9224505c73460c998c7ca3b896f68a2ff))

## [0.21.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.20.3...plugins/kube/v0.21.0) (2026-12-29)


### Features

* **kube:** a list of every workload, and whether each runs as it is meant to ([a262950](https://github.com/this-is-tobi/rta-plugins/commit/a2629509268ca4afcecad1140903da47b068c1a8))
* **kube:** one pod in detail, and what explains its fault ([d69781a](https://github.com/this-is-tobi/rta-plugins/commit/d69781a009e1e940aba8aeb355bc0c7c58e656f6))
* **kube:** the log of a pod's container is read, behind a grant on its namespace ([8fe49c6](https://github.com/this-is-tobi/rta-plugins/commit/8fe49c6e2d4e73c596b1a3734a920151f1ada7c8))
* **kube:** the rollout of a workload is restarted, behind a grant on its namespace ([5cca10a](https://github.com/this-is-tobi/rta-plugins/commit/5cca10a652dd64c9ee7ce16d38e4a42585009435))
* **kube:** the services of a namespace, and whether anything answers behind each ([7be130f](https://github.com/this-is-tobi/rta-plugins/commit/7be130f6efef93c6dfe918ae67d811d911d9eaf8))
* **kube:** which host and path leads to which service ([9719587](https://github.com/this-is-tobi/rta-plugins/commit/9719587d698c0f23176fceb14a3d8536190b99fe))


### Bug Fixes

* **cnpg:** a backup is asked of the cluster that was looked at ([82315ee](https://github.com/this-is-tobi/rta-plugins/commit/82315eefb3dd2ddc2962aed7a909ac4230e36530))
* **kube:** an agent is not given a command an event quotes ([a4ec3f7](https://github.com/this-is-tobi/rta-plugins/commit/a4ec3f784e21a3fbe45a35c406837303a989951a))
* **kube:** an identity is made, and revoked, on one cluster ([a05eb33](https://github.com/this-is-tobi/rta-plugins/commit/a05eb33aece4bbfeed2943e374a1e9d4465c745f))
* **kube:** what failed on a pod is said in the kubelet's own words ([27cef0e](https://github.com/this-is-tobi/rta-plugins/commit/27cef0e5043881ffb6401be23664e9d6a380342a))


### Dependencies

* every plugin builds against rta v0.91.0 ([9555fd6](https://github.com/this-is-tobi/rta-plugins/commit/9555fd64db2ba377d713afd527fef4accfb2b28c))

## [0.20.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.20.2...plugins/kube/v0.20.3) (2026-12-29)


### Bug Fixes

* **kube:** a pod's percentage is that of the container closest to its own limit ([63d248c](https://github.com/this-is-tobi/rta-plugins/commit/63d248cb9a4e431ae0323650c59220a57695a206))


### Dependencies

* every plugin builds against rta v0.90.0 ([98fbcbd](https://github.com/this-is-tobi/rta-plugins/commit/98fbcbd70b631fc61bb9ae2dd11c99261091eabb))

## [0.20.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.20.1...plugins/kube/v0.20.2) (2026-12-28)


### Dependencies

* every plugin builds against rta v0.88.0 ([c26d9d1](https://github.com/this-is-tobi/rta-plugins/commit/c26d9d19d14059049aaf781a1e5c5b6b7b976c29))
* every plugin builds against rta v0.89.0 ([7a1a17c](https://github.com/this-is-tobi/rta-plugins/commit/7a1a17c15a2ba02d7220c7db9c4853fe6516eb63))

## [0.20.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.20.0...plugins/kube/v0.20.1) (2026-12-27)


### Bug Fixes

* **kube:** the current context is graded in the list of contexts ([da191da](https://github.com/this-is-tobi/rta-plugins/commit/da191dabf1e21562998d65f23713522e34a7a167))


### Dependencies

* every plugin builds against rta v0.87.1 ([5113666](https://github.com/this-is-tobi/rta-plugins/commit/51136661496875f5a0432cc17ef7565a05bea239))
* every plugin builds against rta v0.87.2 ([21c00f0](https://github.com/this-is-tobi/rta-plugins/commit/21c00f0c039b3dc8d394bdd290efb91c72a92381))

## [0.20.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.19.2...plugins/kube/v0.20.0) (2026-12-26)


### Features

* **kube:** a pod, a claim and a node say how they stand ([7239878](https://github.com/this-is-tobi/rta-plugins/commit/7239878cecfbfc31cacc9b3a278b1986c1487f2a))

## [0.19.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.19.1...plugins/kube/v0.19.2) (2026-12-26)


### Bug Fixes

* **kube:** no call leaves past a proxy variable that does not read ([350a07b](https://github.com/this-is-tobi/rta-plugins/commit/350a07be40b3707594e12849894c30ccc86aa889))


### Dependencies

* every plugin builds against rta v0.86.0 ([f6fd9e0](https://github.com/this-is-tobi/rta-plugins/commit/f6fd9e0f37a0405cc22c910f1f0dfdb709623463))

## [0.19.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.19.0...plugins/kube/v0.19.1) (2026-12-25)


### Dependencies

* every plugin builds against rta v0.85.0 ([c82af7a](https://github.com/this-is-tobi/rta-plugins/commit/c82af7a3195583dd49e111331b26884bc952386b))

## [0.19.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.18.1...plugins/kube/v0.19.0) (2026-12-25)


### Features

* **kube:** a provisioned service account is revoked from its row ([5aec28c](https://github.com/this-is-tobi/rta-plugins/commit/5aec28c1fe9773d4a5bdb596aaa5d0a2a10af07c))
* **kube:** the ttl of a provisioned service account is read as a duration ([d2e4f4e](https://github.com/this-is-tobi/rta-plugins/commit/d2e4f4e48da78da5f9eff66b6c973eac2ffabd44))


### Bug Fixes

* **kube:** a refusal says which call lists what there is ([f9fb839](https://github.com/this-is-tobi/rta-plugins/commit/f9fb8391c8128ac7611a96532af01c0e373f5548))
* **kube:** a warning read cut short gives no total ([33df1fd](https://github.com/this-is-tobi/rta-plugins/commit/33df1fdc4e06e89b39ff1f4dde63837f828b5122))
* **kube:** an agent is not given what a probe's command printed ([5a8a1d3](https://github.com/this-is-tobi/rta-plugins/commit/5a8a1d3be067d8afc4090130a0895b12dc763d78))
* **pg:** a session seen after a signal was sent is said to be there ([c3d7e49](https://github.com/this-is-tobi/rta-plugins/commit/c3d7e491ffa5a9cebcbdad4129383edcadc4dd86))


### Dependencies

* every plugin builds against rta v0.84.0 ([00467c9](https://github.com/this-is-tobi/rta-plugins/commit/00467c909f692557ec060189f5cfe532d6a9b1f0))

## [0.18.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.18.0...plugins/kube/v0.18.1) (2026-12-24)


### Dependencies

* every plugin builds against rta v0.83.0 ([2d0ae9d](https://github.com/this-is-tobi/rta-plugins/commit/2d0ae9daa71b1f9f7e8a2f596166556985074ca5))

## [0.18.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.17.0...plugins/kube/v0.18.0) (2026-12-24)


### Features

* **kube:** a tile with no cluster to ask says what fills it in ([6d3dfb9](https://github.com/this-is-tobi/rta-plugins/commit/6d3dfb9726f3a2c67b96040d82caacbb2532eeea))
* **kube:** switch to the context of a row ([ca1e71c](https://github.com/this-is-tobi/rta-plugins/commit/ca1e71c7776f7bcfa69c92986b3e3c067fb36d46))


### Bug Fixes

* **kube:** a certificate file the kubeconfig names is not taken for the kubeconfig ([36a4da9](https://github.com/this-is-tobi/rta-plugins/commit/36a4da9ca874d5a031d23def86251cdb23749913))
* **kube:** a cluster that does not answer is told in kubectl's sentence, not in a line of its log ([0598381](https://github.com/this-is-tobi/rta-plugins/commit/0598381ff7702cf0c321a39a46195f009b122d43))
* **kube:** a kubeconfig with no current context is no longer a cluster that did not answer ([9ec230e](https://github.com/this-is-tobi/rta-plugins/commit/9ec230eb7dafc00fcd614dff47fae03396458aa2))


### Dependencies

* every plugin builds against rta v0.82.0 ([1223826](https://github.com/this-is-tobi/rta-plugins/commit/1223826b64844cb508d0dd323f9bce19715f5d79))

## [0.17.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.16.2...plugins/kube/v0.17.0) (2026-12-23)


### Features

* **kube:** a provisioned kubeconfig is drawn in the colours of YAML ([a2f567a](https://github.com/this-is-tobi/rta-plugins/commit/a2f567a710399358b1835d751fd06e3fe8aa6b15))
* **kube:** every line of the overview declares how it stands, and its counts are numbers ([39402de](https://github.com/this-is-tobi/rta-plugins/commit/39402de963d5bd78d310e58ed88d3b8fd6078e45))
* **kube:** the detailed overview has the last warning events, and no two lines share a key ([6ff8766](https://github.com/this-is-tobi/rta-plugins/commit/6ff8766a2f26c5566550753dd0198ca446d24d28))
* **kube:** the overview says why a pod or a node is down, and since when ([17126fa](https://github.com/this-is-tobi/rta-plugins/commit/17126faf93526bacb942c02e287998df4d60b22e))


### Bug Fixes

* **kube:** a certificate a controller renews warns once its renewal is overdue ([b762922](https://github.com/this-is-tobi/rta-plugins/commit/b762922e45147762ec93fc63da75df422222e20f))
* **kube:** a cordoned node that is away is a warning and not a failure ([7a26277](https://github.com/this-is-tobi/rta-plugins/commit/7a26277436218a3534acb6c010b549338e5b5e1a))
* **kube:** a pod that is starting is not a failure, and one left in Failed is a warning with its age ([4cfb7b1](https://github.com/this-is-tobi/rta-plugins/commit/4cfb7b1c0c3b74904474d50654b9731545ef4beb))


### Dependencies

* every plugin builds against rta v0.80.0 ([848ddc2](https://github.com/this-is-tobi/rta-plugins/commit/848ddc2c6a72bffb50c48560f971b7567ac75ca8))
* every plugin builds against rta v0.81.0 ([d905a68](https://github.com/this-is-tobi/rta-plugins/commit/d905a683527373c46cbd338a5e5a19f0144ddda5))

## [0.16.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.16.1...plugins/kube/v0.16.2) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.78.0 ([bd3beba](https://github.com/this-is-tobi/rta-plugins/commit/bd3bebac9b775737cb0f8b85bee933898769b563))
* every plugin builds against rta v0.79.0 ([43dc91a](https://github.com/this-is-tobi/rta-plugins/commit/43dc91af2f7b4283cb4f34371cf15150ebf198b0))

## [0.16.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.16.0...plugins/kube/v0.16.1) (2026-12-23)


### Dependencies

* every plugin builds against rta v0.77.0 ([215768f](https://github.com/this-is-tobi/rta-plugins/commit/215768f182e65ea0df6a913a72d4bed7d4151203))

## [0.16.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.15.1...plugins/kube/v0.16.0) (2026-12-22)


### Features

* **kube:** name a row by its object, not by its namespace ([5dc008d](https://github.com/this-is-tobi/rta-plugins/commit/5dc008db76617ca35cfc7e0cf6b40faf42dc65b4))


### Bug Fixes

* **kube:** name a rollout that is stuck in the overview ([13975f0](https://github.com/this-is-tobi/rta-plugins/commit/13975f0e70d42efb25552548c4fcbc2dc6ce2c4b))


### Dependencies

* every plugin builds against rta v0.76.0 ([55f98f2](https://github.com/this-is-tobi/rta-plugins/commit/55f98f2bd54e0117e12e91b045406ef27f031bb5))

## [0.15.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.15.0...plugins/kube/v0.15.1) (2026-12-22)


### Dependencies

* every plugin builds against rta v0.75.0 ([0edcedc](https://github.com/this-is-tobi/rta-plugins/commit/0edcedc5cf2a4868e8ed705f02b23a18d4f24d80))

## [0.15.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.14.5...plugins/kube/v0.15.0) (2026-12-22)


### Features

* title what a dashboard tile shows ([087c864](https://github.com/this-is-tobi/rta-plugins/commit/087c8648c7721b1be5d8a364374f56f2186c67ee))


### Dependencies

* every plugin builds against rta v0.73.0 ([3f4ac87](https://github.com/this-is-tobi/rta-plugins/commit/3f4ac87b9a97bd6d66282226ef20ec78f9e530bf))

## [0.14.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.14.4...plugins/kube/v0.14.5) (2026-12-21)


### Dependencies

* every plugin builds against rta v0.70.0 ([a58ebbb](https://github.com/this-is-tobi/rta-plugins/commit/a58ebbb9d5c0f2a7f747e917a7a1d046e6fcbaef))

## [0.14.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.14.3...plugins/kube/v0.14.4) (2026-12-20)


### Dependencies

* every plugin builds against rta v0.69.0 ([a4d5c37](https://github.com/this-is-tobi/rta-plugins/commit/a4d5c37b1b67e33ca226284491fceb40cbc697d3))

## [0.14.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.14.2...plugins/kube/v0.14.3) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.68.0 ([ec2e3db](https://github.com/this-is-tobi/rta-plugins/commit/ec2e3db325e535cbf83da1d9b758fbe0002ebcff))

## [0.14.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.14.1...plugins/kube/v0.14.2) (2026-12-19)


### Dependencies

* every plugin builds against rta v0.66.0 ([e3d087f](https://github.com/this-is-tobi/rta-plugins/commit/e3d087ff2f425c59e100ac8e8f8efea72b48bec5))
* every plugin builds against rta v0.67.0 ([71a7280](https://github.com/this-is-tobi/rta-plugins/commit/71a7280f1306f681127749eff4354ca4277739a5))

## [0.14.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.14.0...plugins/kube/v0.14.1) (2026-12-18)


### Dependencies

* every plugin builds against rta v0.65.0 ([a0238ed](https://github.com/this-is-tobi/rta-plugins/commit/a0238edb2833969ba141dd13a57b0d20fb9e7e11))
* every plugin builds against rta v0.65.1 ([7f279e7](https://github.com/this-is-tobi/rta-plugins/commit/7f279e72b1a1b34eb61750c5cac3f0092157cd20))

## [0.14.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.13.7...plugins/kube/v0.14.0) (2026-12-15)


### Features

* **kube:** the declaration names kubectl, the program every call runs ([5317d47](https://github.com/this-is-tobi/rta-plugins/commit/5317d47841db2193e17fd9857399da76678befe6))


### Dependencies

* every plugin builds against rta v0.64.0 ([64b0dff](https://github.com/this-is-tobi/rta-plugins/commit/64b0dff0bae435ace35f344a95d84fd14367442a))
* every plugin builds against rta v0.64.1 ([c7735e5](https://github.com/this-is-tobi/rta-plugins/commit/c7735e5b2a2d72ef3f3bd49c189e79a59fdf8cb2))

## [0.13.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.13.6...plugins/kube/v0.13.7) (2026-12-15)


### Dependencies

* every plugin builds against rta v0.63.0 ([3d1dc8d](https://github.com/this-is-tobi/rta-plugins/commit/3d1dc8d994b4c8fd334b0ff1399408f5218087f1))

## [0.13.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.13.5...plugins/kube/v0.13.6) (2026-12-11)


### Dependencies

* **deps:** update go toolchain to v1.27.5 ([a81a97f](https://github.com/this-is-tobi/rta-plugins/commit/a81a97f23ef2845f0cc0f773dbe94daf179f8908))
* **deps:** update golang.org/x/net to v0.64.0 ([be5c9d7](https://github.com/this-is-tobi/rta-plugins/commit/be5c9d79acc859b8c08ae19badf46b4e5f71dea9))
* every plugin builds against rta v0.62.4 ([bd51f9b](https://github.com/this-is-tobi/rta-plugins/commit/bd51f9b44a9296431b31e446e92e628b4cb5d895))

## [0.13.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.13.4...plugins/kube/v0.13.5) (2026-12-02)


### Dependencies

* every plugin builds against rta v0.62.3 ([82d45a3](https://github.com/this-is-tobi/rta-plugins/commit/82d45a385fca6213817ade4f9e108e7623a661c6))

## [0.13.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.13.3...plugins/kube/v0.13.4) (2026-11-28)


### Dependencies

* every plugin builds against rta v0.62.2 ([2a881a4](https://github.com/this-is-tobi/rta-plugins/commit/2a881a4a430d5aaf299a9ed85003d4cd876a5004))

## [0.13.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.13.2...plugins/kube/v0.13.3) (2026-11-16)


### Dependencies

* every plugin builds against rta v0.62.1 ([1a8666e](https://github.com/this-is-tobi/rta-plugins/commit/1a8666e6a26d9cbdf7b1da7c3f80908112f049c5))

## [0.13.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.13.1...plugins/kube/v0.13.2) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.62.0 ([60231ca](https://github.com/this-is-tobi/rta-plugins/commit/60231ca46f24109bf0b67dcba72731c0e8af84ee))

## [0.13.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.13.0...plugins/kube/v0.13.1) (2026-11-13)


### Dependencies

* every plugin builds against rta v0.61.0 ([1f3a2c0](https://github.com/this-is-tobi/rta-plugins/commit/1f3a2c006780f5d1e9e0562e985591c58c4d5080))

## [0.13.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.12.5...plugins/kube/v0.13.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* **kube:** plugins.kube.serviceaccount.ttl is serviceaccount.provision.ttl.

### Features

* **kube:** a provisioned account's ttl is its capability's own key, on rta v0.60.0 ([5da0239](https://github.com/this-is-tobi/rta-plugins/commit/5da0239fbd78a696e837ab24633f2e7ad58851dd))


### Dependencies

* **deps:** every plugin builds with Go 1.27.4, which fixes a net/http advisory ([005fce6](https://github.com/this-is-tobi/rta-plugins/commit/005fce6077db0aae3456b376d787a95398212c03))

## [0.12.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.12.4...plugins/kube/v0.12.5) (2026-11-07)


### Dependencies

* every plugin builds against rta v0.59.0 ([c57859d](https://github.com/this-is-tobi/rta-plugins/commit/c57859d6da2d8af9d702cc8b466563c48aba5690))

## [0.12.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.12.3...plugins/kube/v0.12.4) (2026-11-03)


### Dependencies

* every plugin builds against rta v0.58.0 ([db026dc](https://github.com/this-is-tobi/rta-plugins/commit/db026dc1ab70f9d896369b21da06d08994885d3e))

## [0.12.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.12.2...plugins/kube/v0.12.3) (2026-11-02)


### Dependencies

* every plugin builds against rta v0.57.1 ([566a619](https://github.com/this-is-tobi/rta-plugins/commit/566a61931af104cd96d14be915f3db91a9a7d521))
* every plugin builds with Go 1.27.3 and keeps macOS's own certificate verifier ([94ae884](https://github.com/this-is-tobi/rta-plugins/commit/94ae884feb8656b4e45509ae85e132561ac6158f))

## [0.12.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.12.1...plugins/kube/v0.12.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.57.0 ([ffb1432](https://github.com/this-is-tobi/rta-plugins/commit/ffb143249bfffce70bd520bedd489d36f3ba1486))

## [0.12.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.12.0...plugins/kube/v0.12.1) (2026-11-01)


### Code Refactoring

* the plugins use the SDK's helpers in place of their own copies ([951cfbd](https://github.com/this-is-tobi/rta-plugins/commit/951cfbdaf691588cf9627196aa1a918468ec0ec2))


### Dependencies

* every plugin builds against rta v0.56.0 ([ffc64b3](https://github.com/this-is-tobi/rta-plugins/commit/ffc64b3b09408d628f22a71fda56a89bb99841c7))

## [0.12.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.11.2...plugins/kube/v0.12.0) (2026-11-01)


### Features

* **kube:** ages, sizes, shares and pressure carry their values ([af2f4e5](https://github.com/this-is-tobi/rta-plugins/commit/af2f4e50deb122b3919e9e09742fe1e037eaeabf))


### Bug Fixes

* **kube:** a certificate that does not parse fails the overview ([ef2f9f0](https://github.com/this-is-tobi/rta-plugins/commit/ef2f9f052066dd9da66f3c9cbe638fc46d778da4))
* **kube:** a status leads with the word it is graded and read by ([4686cd7](https://github.com/this-is-tobi/rta-plugins/commit/4686cd76bf4e39b233787f7bf95b130a7b603fda))


### Dependencies

* every plugin builds against rta v0.55.0 ([fc99005](https://github.com/this-is-tobi/rta-plugins/commit/fc990055df29227268e6b92d9798cfc2158ed4d8))

## [0.11.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.11.1...plugins/kube/v0.11.2) (2026-11-01)


### Dependencies

* every plugin builds against rta v0.53.0 ([86f761f](https://github.com/this-is-tobi/rta-plugins/commit/86f761f8fc4b0c4a687c64e8fe776b6e93417249))
* every plugin builds against rta v0.54.0 ([ca6f44d](https://github.com/this-is-tobi/rta-plugins/commit/ca6f44dfc2dcb7fa3c50eed26f91e2957fde7621))

## [0.11.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.11.0...plugins/kube/v0.11.1) (2026-10-31)


### Bug Fixes

* a hint marks the placeholder it names, which rta 0.52 would otherwise quote ([68242e2](https://github.com/this-is-tobi/rta-plugins/commit/68242e26fb2e3c313fbbad64a907f4d86381dec6))


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([8429cde](https://github.com/this-is-tobi/rta-plugins/commit/8429cde67c4becd869e3a0798bd5786d1226575a))
* every plugin builds against rta v0.51.1 ([0228bdc](https://github.com/this-is-tobi/rta-plugins/commit/0228bdc53a06c1a22db66d2c50471e9fc0b9d313))
* every plugin builds against rta v0.52.0 ([67afd0c](https://github.com/this-is-tobi/rta-plugins/commit/67afd0ce9bd9d743c938de52ac2863b7deec8fb4))

## [0.11.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.10.2...plugins/kube/v0.11.0) (2026-10-26)


### Features

* **kube:** a refusal of one input names it ([52f20b8](https://github.com/this-is-tobi/rta-plugins/commit/52f20b829e014e121b52ad355df5860641471af1))


### Bug Fixes

* **kube:** the server's own "could not find" is not found, not a cluster that did not answer ([527b176](https://github.com/this-is-tobi/rta-plugins/commit/527b176c70f4079c78dc5fb2148e8ea65bb44058))


### Dependencies

* every plugin builds against rta v0.51.0 ([d226efb](https://github.com/this-is-tobi/rta-plugins/commit/d226efb6f18b41cc53221ebb88e286e2b31eecdd))

## [0.10.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.10.1...plugins/kube/v0.10.2) (2026-10-26)


### Dependencies

* every plugin builds against rta v0.50.0 ([81b69b8](https://github.com/this-is-tobi/rta-plugins/commit/81b69b83c2d083fb499b317c35fff82da687f1e9))
* every plugin builds with Go 1.26.10, which distrusts compromised intermediate certificates ([f6c44ff](https://github.com/this-is-tobi/rta-plugins/commit/f6c44ffb57fd9540f407769fb7d300a619913412))

## [0.10.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.10.0...plugins/kube/v0.10.1) (2026-10-21)


### Dependencies

* every plugin builds against rta v0.49.1 ([da361a3](https://github.com/this-is-tobi/rta-plugins/commit/da361a3622b6aa57eddb5f86cd9cae54bb6a4325))

## [0.10.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.9.0...plugins/kube/v0.10.0) (2026-10-19)


### Features

* **kube:** complete the namespaces of a list as they are typed ([e5feeee](https://github.com/this-is-tobi/rta-plugins/commit/e5feeee9afe9605af96c5cb7e7e26425de18a777))


### Dependencies

* every plugin builds against rta v0.49.0 ([8f09b93](https://github.com/this-is-tobi/rta-plugins/commit/8f09b93fffb6458cec01f634d78c839ca0971d9f))

## [0.9.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.8.0...plugins/kube/v0.9.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **kube:** on a connection whose profile fences the namespace, kube.namespace.list and kube.pvc.usage show the namespaces of the fence and no others, and refuse a namespace outside it, where they showed every namespace of the cluster. An operator whose config sets plugins.kube.namespace for the lists of objects now narrows these two to it as well: the key is read by every capability that declares the input, and a call that names `--namespace ''` (an empty array over MCP) shows everything again where no fence forbids it. Both tools gain a `namespace` array in the schema an agent is shown.
* **kube:** `namespace` of the eight is an array over MCP. An agent that sent a string should send ["name"]; a bare string is still read as one name by the host, but a client that validates against the published schema rejects it. The command line is compatible (`--namespace x` works, and repeats or takes commas), and a grant that names a namespace still covers a call that names that namespace. The live suggestion of the cluster's namespaces on the input is gone until the host accepts live completion on a list, since it does so on text only; under a fence it completes from the fence. A name that is not a DNS label (`a.b`, `a/b`, a capital) is kube.name.invalid, where the looser rule for a context let it through. Pods that tie exactly on memory and cpu pressure in the table of kube.metrics.pod are ordered by namespace and name, where the order between them was not defined. A list under plugins.kube.namespace is read by the eight and the overview, and kube.serviceaccount.provision and .revoke, which declare the key as one text, refuse every call while it is a list: write a single name there.
* **kube:** kube.metrics.pod with no namespace and no all-namespaces answered with the usage of every pod of the cluster, and answers with that of the pods of the context's own namespace, each beside its limit. A script or an agent that relied on the cluster-wide default passes all-namespaces (--all-namespaces, or all-namespaces: true over MCP) to have it back, which a profile that fences the namespace refuses.
* **kube:** a script or an agent that matches the code of a kube failure changes `kube.unauthorized` to `kube.auth.failed` and `kube.forbidden` to `kube.denied`, and matches `kube.login` or `kube.credential.missing` where a credential plugin failed in words that were `kube.unauthorized` before. kube.overview on a cluster that answers 401 is an error coded `kube.auth.failed` and no longer a page whose status reads "fail": a reader of that page reads the error. The other messages and hints are the same. No README changes, since no declaration names these codes. The comment on CredentialRefused and the pages of rta's documentation that list the codes a tile keeps refreshing name the old ones, and change in rta with the release that carries this.

### Features

* **kube:** the lists of objects read a list of namespaces, one call per namespace ([e38f02e](https://github.com/this-is-tobi/rta-plugins/commit/e38f02e377d1af8e897a27445cb28e62b9a6b291))


### Bug Fixes

* **kube:** name a refused credential kube.auth.failed or kube.denied ([1bd171d](https://github.com/this-is-tobi/rta-plugins/commit/1bd171d6edd06c6fd0a7dfc8c3f6bff5bc1b4258))
* **kube:** the namespace list and the volume usage hold to a fence on the namespace ([0c56da8](https://github.com/this-is-tobi/rta-plugins/commit/0c56da87d0880f708d691d9a5611a4d3294a3256))
* **kube:** the pod usage of no namespace is the context's own, not the cluster's ([377e248](https://github.com/this-is-tobi/rta-plugins/commit/377e248681f3b71407b6886d5125864c47932402))


### Dependencies

* every plugin builds against rta v0.48.0 ([3c51c18](https://github.com/this-is-tobi/rta-plugins/commit/3c51c1848c10bcffaa8571f5f8009b9d08de8572))

## [0.8.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.7.0...plugins/kube/v0.8.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **kube:** kube.overview's `namespace` input is an array over MCP. An agent that sent a string should send ["name"]; a bare string is still read as one name by the host, but a client that validates against the published schema will reject it. The command line is compatible (`--namespace x` works, and repeats or takes commas). The live suggestion of the cluster's namespaces on that one input is gone, since the host accepts live completion on text inputs only; under a fence the host completes the fenced names. A list written under `plugins.kube.namespace` in the config is read by the overview but `rta doctor` flags it, since the other capabilities declare the same key as text: write a list in the tile's `with:` or in the call, and a single name in the config.
* **kube:** lead the overview with its verdict and show deployments, restarts and skew

### Features

* **kube:** lead the overview with its verdict and show deployments, restarts and skew ([53514d9](https://github.com/this-is-tobi/rta-plugins/commit/53514d9135557d6ac3c694806bad6705f7c64c89))


### Bug Fixes

* **kube:** the overview reads a list of namespaces, one call per namespace ([a5cb298](https://github.com/this-is-tobi/rta-plugins/commit/a5cb29803e2184678d3b500932f948b68c9a6885))
* **kube:** the stats test asks the stub and not the kubectl of the machine running it ([176b167](https://github.com/this-is-tobi/rta-plugins/commit/176b16762eb02fee9987cbc4675a68a2ab1eb577))


### Dependencies

* every plugin builds against rta v0.47.0 ([9da2871](https://github.com/this-is-tobi/rta-plugins/commit/9da2871b3111e8cdb6a0dc7df834465d7b27d746))

## [0.7.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.6.1...plugins/kube/v0.7.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **kube:** read the namespace a fence holds and no other in the overview

### Bug Fixes

* **kube:** declare that a tile of the volume usage is re-run at most every five minutes ([eebcb85](https://github.com/this-is-tobi/rta-plugins/commit/eebcb85f84c4de8498b7a29ba49f9ec1e33b4faf))
* **kube:** read the namespace a fence holds and no other in the overview ([244803f](https://github.com/this-is-tobi/rta-plugins/commit/244803f3fc6b2c77ba05d743d7ea72ebb90ab384))
* **kube:** read the TLS Secrets at most every 15 minutes and share the read with the listing ([2276583](https://github.com/this-is-tobi/rta-plugins/commit/22765835b670946e9d52318a89db6a224f9133ac))
* **kube:** say that no cluster was contacted when the kubeconfig names no context ([fe4db12](https://github.com/this-is-tobi/rta-plugins/commit/fe4db128a3d633ef134788ca88c33cdea7ca20f9))


### Dependencies

* every plugin builds against rta v0.46.0 ([0d5cf69](https://github.com/this-is-tobi/rta-plugins/commit/0d5cf691585edbeb566d4b5f2f3f7597e677ed7d))

## [0.6.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.6.0...plugins/kube/v0.6.1) (2026-10-18)


### Bug Fixes

* **kube:** the namespace, node, context, metrics and volume listings say what an empty one is ([206431c](https://github.com/this-is-tobi/rta-plugins/commit/206431ccc692144af248d26c8f18ef6eff53dc03))


### Dependencies

* every plugin builds against rta v0.45.0 ([22447f5](https://github.com/this-is-tobi/rta-plugins/commit/22447f5591e8209bb00f10c405d91167f44fc213))

## [0.6.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.5.7...plugins/kube/v0.6.0) (2026-10-17)


### Features

* **kube:** a list with nothing in it says what it looked at ([e9cca5e](https://github.com/this-is-tobi/rta-plugins/commit/e9cca5ee61667f96107b03c86fe1212958c8d6b8))
* **kube:** revoke completes the name of a ServiceAccount provision made ([1a7044b](https://github.com/this-is-tobi/rta-plugins/commit/1a7044bbf5a0938c7a00550852439b822ca23b1e))


### Bug Fixes

* **kube:** pod status, ready and restarts are the ones kubectl prints ([fdcd18f](https://github.com/this-is-tobi/rta-plugins/commit/fdcd18f0ff315774070478f0f5a19ce18ee7d6a0))
* **kube:** the node list's pods column is named for the max it is ([78ad7bb](https://github.com/this-is-tobi/rta-plugins/commit/78ad7bb14fa527176589fee644dbd022e89b9329))


### Dependencies

* every plugin builds against rta v0.44.0 ([230d772](https://github.com/this-is-tobi/rta-plugins/commit/230d7728d786610bb5b85c89cec985ba733ea60e))

## [0.5.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.5.6...plugins/kube/v0.5.7) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.43.0 ([7908558](https://github.com/this-is-tobi/rta-plugins/commit/7908558eebe83028cb7f1ae171ae237277854106))

## [0.5.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.5.5...plugins/kube/v0.5.6) (2026-10-16)


### Dependencies

* every plugin builds against rta v0.42.0 ([0ef50de](https://github.com/this-is-tobi/rta-plugins/commit/0ef50debbbd1556949bc831335277bb1477e270a))

## [0.5.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.5.4...plugins/kube/v0.5.5) (2026-10-15)


### Bug Fixes

* **kube:** an unreachable cluster names the kubectl line that asks it ([1477e99](https://github.com/this-is-tobi/rta-plugins/commit/1477e99e3b4e2e38267fb8eeb8da6ae8d9ad314d))


### Dependencies

* every plugin builds against rta v0.41.0 ([3ebb921](https://github.com/this-is-tobi/rta-plugins/commit/3ebb92112242a75fd3001527598335b7863c493e))

## [0.5.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.5.3...plugins/kube/v0.5.4) (2026-10-14)


### Bug Fixes

* **kube:** a namespace beside all-namespaces says where the namespace may have come from ([bc50597](https://github.com/this-is-tobi/rta-plugins/commit/bc50597ddf23eb4e1b6bb3a6d0e390a5293fe216))
* **kube:** all-namespaces declares which input it widens ([9bb098a](https://github.com/this-is-tobi/rta-plugins/commit/9bb098a9f863374401712fed10927f3ae7e50a61))
* **kube:** an agent is told the operator's to fix a missing context, not shown the list ([70ee0df](https://github.com/this-is-tobi/rta-plugins/commit/70ee0df4cdbfaf14132ab2909564335164c86fef))
* **kube:** the list of contexts is not found by environments or switch ([a276e84](https://github.com/this-is-tobi/rta-plugins/commit/a276e84494052d91c1f0ef421c4d09ef75411ea4))


### Dependencies

* every plugin builds against rta v0.40.0 ([1aa756d](https://github.com/this-is-tobi/rta-plugins/commit/1aa756d203748057638d97edad0d0475c95c8737))

## [0.5.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.5.2...plugins/kube/v0.5.3) (2026-10-13)


### Bug Fixes

* **kube:** the list of contexts needs a grant for an agent ([e8f63e7](https://github.com/this-is-tobi/rta-plugins/commit/e8f63e7d4f40588a6be584a9e8841ef0fb79d8db))


### Dependencies

* every plugin builds against rta v0.39.0 ([04e0458](https://github.com/this-is-tobi/rta-plugins/commit/04e04583649d587c040cd28d82f5e0a6c4b3cecb))

## [0.5.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.5.1...plugins/kube/v0.5.2) (2026-10-12)


### Dependencies

* every plugin builds against rta v0.38.1 ([55255dc](https://github.com/this-is-tobi/rta-plugins/commit/55255dc0a07a9f3543eab5db21808f59df0ae679))
* every plugin builds with Go 1.26.9 and golang.org/x/net v0.60.0 ([d4918b6](https://github.com/this-is-tobi/rta-plugins/commit/d4918b6e7939372a07c5ae89301fbeb24c169901))

## [0.5.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.5.0...plugins/kube/v0.5.1) (2026-10-07)


### Dependencies

* every plugin builds against rta v0.38.0 ([aa66bba](https://github.com/this-is-tobi/rta-plugins/commit/aa66bba2b576abe5439ef4049385a13cacb32d00))

## [0.5.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.10...plugins/kube/v0.5.0) (2026-10-06)


### Features

* **kube:** an agent reads a short text for four capabilities over its budget ([0925aa5](https://github.com/this-is-tobi/rta-plugins/commit/0925aa5de6c497d8d3e9ea862966be5ce4e9e9da))
* **kube:** search words, examples and kubectl's own -n and -A ([32dc06b](https://github.com/this-is-tobi/rta-plugins/commit/32dc06b7f2880f3434a6576b869fda76c1f1466e))


### Dependencies

* every plugin builds against rta v0.36.0 ([690560f](https://github.com/this-is-tobi/rta-plugins/commit/690560f66a757ffbc219fba35a384725820bfdbb))
* every plugin builds against rta v0.37.0 ([d524fb6](https://github.com/this-is-tobi/rta-plugins/commit/d524fb6f6bbeb64a132b2dbbe007424748539761))

## [0.4.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.9...plugins/kube/v0.4.10) (2026-10-05)


### Code Refactoring

* **kube:** a credential plugin is named by its path's last element after a slash ([bdabe8a](https://github.com/this-is-tobi/rta-plugins/commit/bdabe8adefccd19a9a857f927687873990d64a56))


### Dependencies

* every plugin builds against rta v0.35.0 ([37f4999](https://github.com/this-is-tobi/rta-plugins/commit/37f4999177d1401e0d80a7be47a1caacfcde4845))

## [0.4.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.8...plugins/kube/v0.4.9) (2026-10-04)


### Bug Fixes

* **kube:** a kubeconfig with no current context names the calls that make one current ([fc4c188](https://github.com/this-is-tobi/rta-plugins/commit/fc4c1882811bb419796dd9f4ae7d8634f31d72f8))
* **kube:** the apiservices check a missing metrics-server offers asks the context the call read ([d25cbc0](https://github.com/this-is-tobi/rta-plugins/commit/d25cbc0f90d144aaeaab18a372fa0961e43d28f9))


### Code Refactoring

* **kube:** the revoke a partial provision names gives the profile and context with the SDK's ([cf5af1b](https://github.com/this-is-tobi/rta-plugins/commit/cf5af1b5165cf4b12c1085e9203d6ba1f51d1a41))


### Dependencies

* every plugin builds against rta v0.34.0 ([b212d16](https://github.com/this-is-tobi/rta-plugins/commit/b212d165ced0e7aaf112a9be37a56178d950cbe2))

## [0.4.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.7...plugins/kube/v0.4.8) (2026-10-03)


### Code Refactoring

* **kube:** the grant a provision is sent to name is spelled by rta's SDK ([6c03166](https://github.com/this-is-tobi/rta-plugins/commit/6c03166ec10b8427e444b8ae83e4f4fc4e0ed589))


### Dependencies

* every plugin builds against rta v0.33.0 ([52132bb](https://github.com/this-is-tobi/rta-plugins/commit/52132bb83099d3ff1b2299150ce8249b8e345f3e))

## [0.4.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.6...plugins/kube/v0.4.7) (2026-09-29)


### Dependencies

* every plugin builds against rta v0.32.0 ([c9b5ed6](https://github.com/this-is-tobi/rta-plugins/commit/c9b5ed66ef7bf7b825878b8d7307ade9963cc294))

## [0.4.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.5...plugins/kube/v0.4.6) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.31.0 ([635cbe4](https://github.com/this-is-tobi/rta-plugins/commit/635cbe46053dbb20f598fa57ee30d5fc55231222))

## [0.4.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.4...plugins/kube/v0.4.5) (2026-09-28)


### Dependencies

* every plugin builds against rta v0.30.0 ([df1097a](https://github.com/this-is-tobi/rta-plugins/commit/df1097ad5b38f9d45c1f7efd4dd48a941b9e62d8))

## [0.4.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.3...plugins/kube/v0.4.4) (2026-09-28)


### Bug Fixes

* **kube:** a message names capabilities and inputs the way its reader's surface gives them ([5867f36](https://github.com/this-is-tobi/rta-plugins/commit/5867f36210e05e34c5da1069b2a9d333a7c6b9b8))
* **kube:** a partial provision names the revoke that cleans it up as a call rta takes ([24016d6](https://github.com/this-is-tobi/rta-plugins/commit/24016d685b1f60b09d5cc4d4a938a484f4730f31))
* **kube:** switching to a missing context says when the kubeconfig has none at all ([c76ff75](https://github.com/this-is-tobi/rta-plugins/commit/c76ff7590d9588e1f4fdcd2f38e58bee0f75cec8))


### Dependencies

* every plugin builds against rta v0.29.0 ([af6b7e9](https://github.com/this-is-tobi/rta-plugins/commit/af6b7e93f56ab6311467c0c7bfe64f4728d41486))

## [0.4.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.2...plugins/kube/v0.4.3) (2026-09-27)


### Code Refactoring

* **kube:** a pod's memory is summed as the uint64 it is parsed as, as a node's already is ([d7fe863](https://github.com/this-is-tobi/rta-plugins/commit/d7fe863004e18d2dd92585cf3a1fe30e67dfe53d))


### Dependencies

* every plugin builds against rta v0.28.0 ([c75c7cb](https://github.com/this-is-tobi/rta-plugins/commit/c75c7cbb87beb645ace0f47544050f3dfab26d84))

## [0.4.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.1...plugins/kube/v0.4.2) (2026-09-26)


### Bug Fixes

* **kube:** the directory a minted token is written into is not world-listable ([f63261a](https://github.com/this-is-tobi/rta-plugins/commit/f63261ada74a630e2776cc63387cddc10253ec32))


### Code Refactoring

* **kube:** answer two findings where the linter reads the code wrong ([449bce0](https://github.com/this-is-tobi/rta-plugins/commit/449bce000afabd636cf378fe247ee16f44bb4cee))
* **kube:** take the tilde rule from the SDK rather than keeping a copy ([8834101](https://github.com/this-is-tobi/rta-plugins/commit/88341019e3af7612e193fca77a455cba37663624))


### Dependencies

* every plugin builds against rta v0.27.0 ([edbb623](https://github.com/this-is-tobi/rta-plugins/commit/edbb623be49fbb2eb4fe0d64f120a05a33447375))

## [0.4.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.4.0...plugins/kube/v0.4.1) (2026-09-22)


### Dependencies

* every plugin builds against rta v0.26.0 ([0d9cc23](https://github.com/this-is-tobi/rta-plugins/commit/0d9cc23380589dd053184cc810060677d394d29a))

## [0.4.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.12...plugins/kube/v0.4.0) (2026-09-21)


### Features

* **kube:** a kube.overview tile re-runs every minute, not every few seconds ([778f998](https://github.com/this-is-tobi/rta-plugins/commit/778f9982ecdbc7f6a467aa01eedc382f48d5b1fb))


### Bug Fixes

* **kube:** a credential plugin that is not installed is said so, not reported as an expired one ([edbcf01](https://github.com/this-is-tobi/rta-plugins/commit/edbcf01899419227b4d2d818359c802eeac36923))
* **kube:** a credential plugin that refused is a sign-in problem, named with its plugin ([b89d165](https://github.com/this-is-tobi/rta-plugins/commit/b89d165bc890849a2c7c44a2adf286b6db5c2c5f))


### Dependencies

* every plugin builds against rta v0.24.0 ([ea45517](https://github.com/this-is-tobi/rta-plugins/commit/ea455173a5b24222c85fb9e46acc8b9d109af76e))
* every plugin builds against rta v0.25.0 ([85e0797](https://github.com/this-is-tobi/rta-plugins/commit/85e07975746df2fba744f54ef3371944e09995a2))

## [0.3.12](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.11...plugins/kube/v0.3.12) (2026-09-20)


### Bug Fixes

* **kube:** a bare ~ in --out is the home directory, not a file named "~" ([e5e7e2e](https://github.com/this-is-tobi/rta-plugins/commit/e5e7e2e17fef9cce4902998bfb0fefe502941aa7))
* **kube:** a token file that could not be closed is reported, not called written ([5313efa](https://github.com/this-is-tobi/rta-plugins/commit/5313efa43c9859258dd27a9c516bfc2e95e45384))
* **kube:** three reads that could not answer said nothing about it ([27ddd46](https://github.com/this-is-tobi/rta-plugins/commit/27ddd46ca3eb25f65fbf9a7c93f6999ee3c93c8b))


### Dependencies

* every plugin builds against rta v0.23.0 ([57431e7](https://github.com/this-is-tobi/rta-plugins/commit/57431e7e41a9e6d04ad1b958d1591152bae47ccb))

## [0.3.11](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.10...plugins/kube/v0.3.11) (2026-09-19)


### Dependencies

* every plugin builds against rta v0.22.0 ([58621b2](https://github.com/this-is-tobi/rta-plugins/commit/58621b2ad2a0ae86e56f727d470926464910dd41))

## [0.3.10](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.9...plugins/kube/v0.3.10) (2026-09-16)


### Dependencies

* every plugin builds against rta v0.21.1 ([9640323](https://github.com/this-is-tobi/rta-plugins/commit/96403231818ff10806ed0ca85f700620aa1fdfbd))

## [0.3.9](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.8...plugins/kube/v0.3.9) (2026-09-14)


### Dependencies

* every plugin builds against rta v0.20.0 ([3c19f27](https://github.com/this-is-tobi/rta-plugins/commit/3c19f27c685ad039754bff6ffeaf458abf0ac4c9))

## [0.3.8](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.7...plugins/kube/v0.3.8) (2026-09-14)


### Bug Fixes

* **kube:** parse the nanocore cpu usage metrics-server reports ([16f62c9](https://github.com/this-is-tobi/rta-plugins/commit/16f62c968ec44acc6300f9247f9893fced6b30aa))


### Dependencies

* every plugin builds against rta v0.19.0 ([d034909](https://github.com/this-is-tobi/rta-plugins/commit/d0349098fc102306562ce8223ba4dbda6c3146d1))

## [0.3.7](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.6...plugins/kube/v0.3.7) (2026-09-13)


### Dependencies

* every plugin builds against rta v0.18.0 ([bc1a072](https://github.com/this-is-tobi/rta-plugins/commit/bc1a0726f923dea40b71355ffabb5395eef9f827))

## [0.3.6](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.5...plugins/kube/v0.3.6) (2026-09-11)


### Dependencies

* every plugin builds against rta v0.17.0 ([0280b69](https://github.com/this-is-tobi/rta-plugins/commit/0280b699951f4b1c85a5c125f8c01789a65062a5))

## [0.3.5](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.4...plugins/kube/v0.3.5) (2026-09-09)


### Dependencies

* every plugin builds against rta v0.16.0 ([587bb90](https://github.com/this-is-tobi/rta-plugins/commit/587bb9059aa623bab8a88a9b5556f0c6f5320037))

## [0.3.4](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.3...plugins/kube/v0.3.4) (2026-09-08)


### Bug Fixes

* **kube:** bind the namespace on serviceaccount.revoke ([cc78fe1](https://github.com/this-is-tobi/rta-plugins/commit/cc78fe102d72c1814d87bfc1c55638abebd4c903))
* **kube:** validate the namespace before it reaches a raw API path ([e468da1](https://github.com/this-is-tobi/rta-plugins/commit/e468da128fc213c2f173525a8afe8714894fc57b))


### Dependencies

* every plugin builds against rta v0.15.0 ([a8203b7](https://github.com/this-is-tobi/rta-plugins/commit/a8203b7c0377c3c9440dd1940a34d74679840270))

## [0.3.3](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.2...plugins/kube/v0.3.3) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.14.0 ([4165a34](https://github.com/this-is-tobi/rta-plugins/commit/4165a3402bcbcbb4065a292d74942ebaa96950b2))

## [0.3.2](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.1...plugins/kube/v0.3.2) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.13.0 ([5b90f0f](https://github.com/this-is-tobi/rta-plugins/commit/5b90f0fa7f7ab18769820df68d51cee0041fe3cd))

## [0.3.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.3.0...plugins/kube/v0.3.1) (2026-09-06)


### Dependencies

* every plugin builds against rta v0.12.0 ([887d933](https://github.com/this-is-tobi/rta-plugins/commit/887d933329fad6206abdcd576ebe509915c46931))

## [0.3.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.2.1...plugins/kube/v0.3.0) (2026-09-06)


### Features

* what moves a whole store, or mints an identity, is declared for the person at the terminal ([858d399](https://github.com/this-is-tobi/rta-plugins/commit/858d3998105b6799a534522daf3114bc0c80126d))


### Dependencies

* every plugin builds against rta v0.11.0 ([e2a63c9](https://github.com/this-is-tobi/rta-plugins/commit/e2a63c9e32dfa8f8a969ea47ee77a8a5540af691))

## [0.2.1](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.2.0...plugins/kube/v0.2.1) (2026-09-05)


### Dependencies

* every plugin builds against rta v0.10.0 ([f3dd4b3](https://github.com/this-is-tobi/rta-plugins/commit/f3dd4b32fe9ac781906511658718d80329192f07))
* every plugin builds against rta v0.9.0 ([55d5047](https://github.com/this-is-tobi/rta-plugins/commit/55d504748e26a08aa25bcb300d90a136fbab7395))

## [0.2.0](https://github.com/this-is-tobi/rta-plugins/compare/plugins/kube/v0.1.0...plugins/kube/v0.2.0) (2026-09-05)


### Features

* every preference an operator would set once is a config key ([a9f77b0](https://github.com/this-is-tobi/rta-plugins/commit/a9f77b0cd0f77ed080809d576e9a09027a0913ec))
* the scope a call works in is a flag a profile can carry ([763fe58](https://github.com/this-is-tobi/rta-plugins/commit/763fe58bdcacfd3a677e491af99c8c42ef2a5d3f))


### Dependencies

* every plugin builds against rta at its own name ([cc611ce](https://github.com/this-is-tobi/rta-plugins/commit/cc611ce000918ec4309ee33cfc6e4ee8315c69cd))

## 0.1.0 (2026-09-04)


### Dependencies

* the plugins become modules of this repository, pinned to rta v0.6.0 ([0428e9d](https://github.com/this-is-tobi/rta-plugins/commit/0428e9d8fda18d74bc1e76ecf1ffb5d5469d853c))
