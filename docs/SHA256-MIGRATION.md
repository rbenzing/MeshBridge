# SHA-1 to SHA-256 commit map

On 2026-12-11 the repository was converted from SHA-1 to SHA-256 object IDs (`git fast-export | git fast-import` into `git init --object-format=sha256`), to match the SHA-256 GitHub remote. Content, authors, dates and messages are unchanged; the coordinator verified this per commit (metadata, tree listings, and byte-identical content at the tip). Commit IDs cited in the ledger, CHANGELOG, HANDOFF, evidence and release ZIP names before this date are **SHA-1** IDs; this table maps each `main` commit to its SHA-256 ID.

| SHA-1 | SHA-256 | Subject |
|---|---|---|
| `c476579bed7bfecc692bc50be3393023f34c3a1c` | `89881aaf1a5882c38df43ba058e2acbaebfc3c5e3d22f24e0aae9644b95ed7aa` | Merge 0.7 backend follow-ups: key-recovery registry, profiles crypto dedup, maps/problems, self telemetry ingest, scheme-relative tiles, MeshCore trace |
| `1cd9f11d28d1602d009013fd6e14714d12b5ee9b` | `ae7195b0b266e7f7357b6f36e1e58eb7e77ebd37657613262ddaa88c9bfe6e3f` | evidence: 0.7 follow-up cross-version (profiles both directions), CLI key recovery for all stores, tests, checks, e2e 12/12 |
| `51904fe80bf9c671a3dd4baa321af69278aed082` | `a33ea5019ba31b55050f5aceaf305c97b622dcf87be056a36fc01419e78f948a` | 0.7 follow-up: key recovery registry (observations), profiles on vault helper, maps/problems, MeshCore self telemetry and repeater trace, scheme-relative tile URLs |
| `8fa21c0a93215203a42d50eb76f81cb52c91e2a9` | `0ba3a0df091dc6fc98d2bdc290449109f93775623c8ad3c35054e9888ba951d3` | Merge 0.7 maps-topology backend: encrypted observation histories, offline PMTiles packages, traceroute, exports |
| `82551c1b5ead1cfce66c158e599105b246cca882` | `c199b79c6fbc5bccf49f85e41966fd5b785e83ee394c375f80f5aed23176be1d` | evidence: go test ./... on the final 0.7 maps backend tree |
| `e7fa7f91cdcacb6fca532f9b9c08547a72702f20` | `d0c1e87781b8bc68ce0b811c8f6b142248cb31e0b2250c69a4ac1f9f8008f06d` | evidence: 0.7 maps backend e2e (12/12), fuzz, performance and checks |
| `d6e8579ea2ed2d73c7f5f59f128f3bdb0c5f0d15` | `f3f9b005f06809e55ed62365b4c6bdc88b81728dc5c1c45809c7ae1a365619b0` | observe: clamp device clocks before field times; docs (data model, provenance, privacy, PMTiles audit, simulator traffic); evidence |
| `ba98698d994e267c8900a8b9c4853c191bd9397d` | `943a6e2aa0db2071b04ce03000d5133efb4100b170e5d8c907eb5ac59657e80b` | observe: simulator observation traffic, group commit, tests (store, translators, export, end-to-end) |
| `39baedd9fe3e717572026401396d1cdfcdbe67d0` | `401124c1fc1a82b4a33a50b6e14b95a0d334fcf739211010863ab8f0c97acbb2` | observe/maps: encrypted observation histories, ingestion hooks, PMTiles packages and API (WIP, tests pending) |
| `c2243c3ca54d07a6bcc2c29293353c9d458c6db0` | `fb4cb1c191e93c0a056d287fc75dbd86312a2c6c03384bf05ff783b39080b440` | docs: maps/topology API contract (0.7 backend, verification pending) |
| `aa5ca2d6a6f2bdc89c7e9b0943dfd2808b1703fd` | `3c901361a9e95b5bfae52693c67afa80edce650bc14815632ef2aadd7d9641fe` | Ledger: meshcore-admin implementation complete (open -> blocked on hardware) |
| `0ab191990d63d878cb0456c702f65d74ee37233e` | `518e8c7138412583c6262c6bb31d97109ee7428bd3aed8ced40c52e22370156d` | Merge MeshCore completion UI (self telemetry, strand-risk sets, remote passwords) in both front ends |
| `8794629f71b830f44f1db8bd183d48b8dc2a41de` | `11750c67b05981880bb136afdbdc1cb298cf44a6f80b16bf1eb71860371ae85d` | MeshCore completion UI: self telemetry, strand-risk remote sets with pending note, remote passwords |
| `fe405e571e7a578f07792bfe195e767586643347` | `4c088590dd8d49732cdc60ffd4ece8b0d337015db8a61467051ac50676899ad7` | 0.6.21 release evidence and handoff update |
| `8dc5322be00b53dac8d157bd32c147f615234683` | `8488067efced0cbd0053fcfb46e091267f129e960fa7c7656367f6311234816d` | Release 0.6.21: version bump, GPL-3.0-only package metadata, changelog |
| `a4ed54000c98f1c637e82152cdb40675c2d612a1` | `a5ca72be96e68fedb61baa53e891f4b2f943faf48f3131285f3aa99e1d70b21c` | gofmt internal/protocol/meshcore/client.go |
| `7e5717adb417cb1df42bf3b16d7de471dfad0aa7` | `97de9377f5cf5371f4bf05935dc615cced4a85ecc8a43f72bab4c1f8478863fd` | Merge meshcore-admin completion: self telemetry, sensor CLI, remote location/RF/passwords with strand-risk gating |
| `3526a989e76cbff9f2e6dfac6895b60dc368238e` | `ad4bd22cb7a17e9fcedb3d6af7dc21f246c880fad2ae54b5d98c4d5d9fa22652` | meshcore-admin: self telemetry, sensor CLI, remote location/RF/passwords |
| `84a4dd7bd5ee1e2ef05bb3371e11d406039f39d9` | `985d3fa30e3bfcedaf2297b9f667748c1ba5f328dc08274f8d9294b63736acee` | Phase tracker: record owner override to start 0.7.0 code and GPL-3.0 relicense |
| `adb6f98838d6fadaaca94a8a7285b5b77156a852` | `80ade53a33b8d70544dd36f4b3482b9a3f5c5c2fe3755fd5196fb888b0ea83fe` | Relicense MeshBridge to GPL-3.0-only (owner decision) |
| `0542dd8aff9f7998d74864b363c60cbebb9cb924` | `67da2affd771aaf470621363003f8db5feb2eb931df2bdcfa234d62449147533` | Merge field-metadata UI (both front ends) and role-only channel enable |
| `47e4ad46183939c6d62f71cd7618e2718893cd29` | `c1f003ffd07472071c8be3a5284316a45688ab62772b5c8ee467f0ed3d560212` | desktop: dialog UIA test posts keys to the WebView2 widget (no SendKeys); field-metadata evidence |
| `1caab6feaef9434a72bb9559699649a24e6684a6` | `dbd07be2c82588803e82958b7c324d362e0797ee4ccc9e7a80cd306b350845f5` | Meshtastic editors from field metadata; channel enable sends only changed fields |
| `eb8cfad3a8c6e5a94e101205017488c11f8473fe` | `cbc4a7b7b05aae66dd151240e7601c50841deb25dc5a797424bc172c54f7fe41` | Ledger: record 0.6.21 code-complete vs verification-pending evidence |
| `4d4bdd8554d13f455271f6f030f8570c7aee48fa` | `58cd9168c3b88125b92e3f9cb25043c6bec0b70cb7048f6c61179f3930113b7c` | Merge Meshtastic field metadata (single source with validation) and firmware-correct channel enable |
| `2707cc824d4005adec10476fdcf70325cf289358` | `482d2d4aea24d3d8f984180fe50f45dc7b86540804998089bfee0530dadfb01d` | Meshtastic field metadata for editors; safe channel enabling |
| `b6ee2d07829f2a19863dfb39ce1c3f9e23f12284` | `537b6b52f486fcc3b2cf05c91e7655497101d2196ce2fd3004c5a3e6cb94f6b5` | QA evidence: coordinator e2e browser chat runs on main 2a4b5d8 (12/12 x3) |
| `2a4b5d8699e1d52e43293acc50e8f4cd31d0b84d` | `7cc8ee6bb2cf939b872743342d7a89d4b0d4504874c166fc5ad0d5c877e3f0f8` | Merge Meshtastic settings UI (both front ends), D1 a11y roles, D2 persistent validation, delivery styling |
| `2b02b44af1c836348094a4d517a6d9a0dab10b14` | `a04b3af8bc0259e526aeccaf2ccc23a0db5dadbe3b24ec84d0fea895c80294b0` | desktop: root go test/vet after merging main 9223618 |
| `b8131db7dcfb71334917e93f59d7f215d147c69a` | `aa2044f2df53ef37ce7b5f96c86f393283c9be1ec7116df8992056a78574a140` | Merge main into desktop worktree |
| `6c815395f21fdc9934ceae5d15c4222789ba5ba3` | `77bb655e2dbbf969d497b1fbab30fabc2a2643769678447707e58c01dba79ee6` | desktop: Meshtastic settings UI evidence (redacted) |
| `5010ade7006f1a900a4cd545d0ff99ed65723073` | `ccb3730ce3228fe950e53d260a9df3bed868b8d1edbf5980324bb66f25d98c7b` | Delivery status styling: implicit ACK unconfirmed, routing failures as errors (both UIs) |
| `e3ed106bfe1e6483d2e7dcf4e2c498e65670c66e` | `fb630c28b607f7c4b95f5f993194d6a5971daa8dbc46b9b5bea7f32010a5ed40` | Merge main into desktop worktree |
| `b09a30a01914d3c7ea9de42a12028747528200b8` | `0b228b81aa4f6a55c907ab3576ef84a6cbfeb7193584f6ee385702aad13a549b` | desktop: native dialog UIA test uses the Meshtastic full-backup open dialog |
| `906374fd289e4766599196eaed188c7db05872ad` | `e96f55d8aec9d974852eb40c316e633bd9c77c93b065d3f6f2f080483ec21f9b` | Meshtastic settings UI in both front ends; QA D1/D2 accessibility fixes |
| `ef85f92491dc121aafcde4b5bd9ffa569edecada` | `18ed63e319c1be65aafa141a0a04c3e384082d1d61d1d9c7dd68d928ac4a5e91` | Merge main into desktop worktree |
| `6a42ba9fcfc733aee2c78b5624fbe93fa9bee6b0` | `0dccde11fa3efcb858e9bf3ae9dc2a3df092e5add199a453768929ff5e3e3881` | WIP: Meshtastic settings UI (browser), D1 roles, D2 persistent composer error |
| `be99f97eac9c5efce33f8229c7cea575f0fd86aa` | `8a505951ffaf4e3c2a6e8d888c65494cbc2a49a377fe4e74f258453740a58664` | Merge main into desktop worktree |
| `fcec5e5f8d683d02033263ddb88d138fb8b438ec` | `9d2138f1cb46deb11ed48394be301a19971051291d33686e1fc9e07496a77e39` | WIP: Meshtastic settings UI (desktop) and smoke |
| `b92fb76d9d3468cdd247ee4f4d7658ee51e592d3` | `f3cafb52075d96f7684461de992f9907124a8f6aa6ce5acadf821d39938ccc6c` | D3: correct broadcast history label documentation; scenario 12 asserts actual label |
| `eb24ab32e36e658ae82ccd63c3a201021dd67767` | `2b0fb6fb6110eb914cc6dfbf860d09a0d5f4ca305e00bc68ffdeb32ba617e76c` | Merge QA e2e set 2: new simulator/label coverage (10/12 pass; D1, D3 open) |
| `e8744944f442478758aa33e2e5e3782795a1856a` | `613016c7dc458c9be5d18ce0f93d653bab1862264d3fdf3b6ba52f70bebc95d4` | QA: browser E2E suite updated for new simulator delivery semantics |
| `92236180b8f52e61ad95808bbdd42401186227d1` | `7c294eeeb3e9c3432f5ab8b251398c91d1c395a118719656a849891140056878` | Notification E2E: measure settled arrivals instead of assuming one per post |
| `66dd5cb81d032aa015a8c1a9cc1384b7ff832255` | `9ab559d2c75ba1f596d28095021bef737d35af22a6b66ff6c3dd91e9bde83dfd` | Merge storage/security: Windows notification E2E, network-identity fail-closed audit, BLE buffer ownership, secret canary tests |
| `226fee7db500e6b86c37bb2174520f0e51935e3a` | `56100c3e4520aca2c62754236df7a367d326957431dc59460860f8d62bdfcd68` | 0.6.21 security: notification OS verification, identity fail-closed audit, BLE buffer ownership, secret audit |
| `89d04a517e3f710b1757984eb4eef24100b267d9` | `f8025622129e7dceb2e3ad056147829f4bb65aefda9ccd4793576ac89c28f5c2` | Merge Meshtastic delivery labels: destination vs implicit ACK, named routing errors |
| `1103d7a4f5c9d9afbef75b7a750fba485b6e4a00` | `dba5832bddbaa26392b37549fd89aeda1b8dbebf3e50ba5a0dcfb0d45413a33c` | Session routing correlation test: new delivery labels |
| `d7c6b09527e63e123ae25bdacf99153a993a0a4b` | `637789f94c22ab4fb8f38a51e4a8cd5d1c0998c3996bfffbf89e6d4f335131db` | Merge branch 'main' into worktree-agent-afb9ca20dee20a8dc |
| `9c5bf5c52525a16fd66f58d354db1292a5cb7906` | `d6860580a4d937e9b4eb1739ff2a761bb8c2b109a025cc9cac7421813c198103` | Merge MeshCore simulator ACK outcomes and incoming DMs |
| `e972ce70eddab8cfa28b50aba719db7fe9fa7207` | `a257ce853721d24fb18a83d8501974947f93550e0b505e95924d9adc1b9642b2` | meshcore simulator: deterministic ACK-behaviour and DM-reply contacts |
| `4eba60d2d11fa56c9d72cc7505bd76fbbf14ba6b` | `2d5d2edb9d1bf990eff7b5f08aa3b3f11a9bc406b7691a4c72cc02b77ad25e03` | Meshtastic delivery labels: destination vs implicit ACK, named routing failures |
| `57225032fd41cd80cdd02cd0a0e96cfdd5537f3d` | `b7d91db8ee0d32799dfeb3f4afaf931673bf384c8cd663d39faa356231e62162` | Merge Meshtastic simulator routing ACK/NAK and incoming traffic |
| `5684147a205682d0338a32448e26af7d27ee7577` | `12fcfc1be79a50b6bf962c46ec31c6d1328614cc8e116e72bd2ae330e6a0573e` | Meshtastic simulator: routing ACK/NAK, unreachable node, channel and unsolicited traffic |
| `72837a7cdde15ece29f6dcef65baf642a46fa12d` | `45da702822dfafb452ce1d4b742fd6dbce85a67c3f447ab4c3bb153ce7ad15d8` | Merge QA browser E2E chat suite (runtime-chat-validation, browser portion) |
| `5babf4df87cb1c689365c63b4e34e25e4da154b8` | `47a38813a15cae6e74b617c627a76adde3eba74f075338306c0d0cdc66e36ec3` | QA: browser E2E chat suite for runtime-chat-validation (simulators) |
| `def9efe2ee00c6fb7802723a7395e517dfa5d540` | `22cbde7dfcb39813057064bd0102ddfb0b50b21c46ca216286f3de6e8733947f` | Fix deadlock: admin routes over a browser BLE lease |
| `4cb28a7a9e01548a896522e52e2338c3dc82d750` | `89c5493371cfb2bf1d099fad16e77af1688ac335b42997cbe0ce59664cb4a1b0` | Merge MeshCore admin UI (desktop + browser), restart-test reopen proof |
| `12bc7bae879387c20f413ccbfec5c1730798a964` | `7c4a1c83401417e2eab9222a6105b006ac2d1dbeca4a4d95cd0fccd3c1e5804c` | desktop: MeshCore administration UI evidence (locked build, native smoke, restart, dialogs, Playwright) |
| `9ad0b3772b1bedc3987d0d38b1860bb67646923e` | `37db0cdc85476618d94bc67a795f851f1948e0156acbe8dfa553f98e644a5a1b` | Merge main into desktop worktree |
| `29ccc7aa8bd61865b3c795c225635a70188c6e00` | `7cb778d4689155bd91136129c15948523ae8e5377bdd98bdfa8fde22619466f2` | Merge Meshtastic write strategy: direct writes unless the edit reboots anyway |
| `5d579492ae1d1f4d693879726b2de86458732efd` | `2d10fdf5ac9a33235becef261ae9b6dbcb68d92ede8b3d67dfb01871cf2a69e4` | Meshtastic write strategy: check log |
| `46ab58cf11b7fb60f717f27510d18059bb3a2d2e` | `0265c2716e16d3a5ec8b3cee3488d1a6994656f9a4e6836f373ee990e8e90870` | Meshtastic writes: plan direct vs transactional per edit from the firmware table |
| `bfe335bd4cfcfb0b5718515f732fe7dabf0f14d8` | `59467111d8ef2169823e9ac32cb2a0a7a15e72a66b81273934f4e9fd0c7b8404` | Merge meshtastic-config Go-side integration: reboot-aware verified writes, generic sections, channels, owner, v2 backups |
| `e5bc7d45e86329c9c88cc2006697ebc84807c59d` | `8232f5f18e1362777ba1b67e661a54d3e4b5b72d3b158169ab892bd50acbc19e` | Meshtastic integration: check log after merging main |
| `e356da69a22648cd2df413e33bd7539d8803ab30` | `170bed2e6f18ac2eb3da2d140943228a95ec87f800b123515a81930d1bc9a61a` | Merge branch 'main' into worktree-agent-afb9ca20dee20a8dc |
| `692381c063ae332880680de77f885e102121fc2e` | `ca5b61b37bc43d0fbb2a5c5f08002581ce75fa99d9bd1e3f66116370eb81ea37` | Ledger: database-foundation pass (Windows evidence, independent QA); desktop-stack pending Go dependency audit |
| `6e01b931b653b42eb26c4943c322804fa0b9dbb3` | `77297b5a9e5dda061e5a627af3e6a2d7ef202af9334eb7c2f291aa14f1f9cec4` | QA evidence: independent locked native build, WebView2 smoke and restart cycles at cc4462f |
| `3741b6a0fa70406b69c78616e4cdf35fe8dd00f4` | `fcbafa1de018e27116f0085f023dea1ef77a81e4c835bf11f4f060cf5bd80579` | Meshtastic settings integration: reboot-verified transactions, section API, channels, owner, backup |
| `834ae5f0a2bb7b84e695b370e1a5030a0c7d94ef` | `7e70a79aaa6fd4c0efd89e1bc741fbebc89f7c31d7fe0220f4236b2b932eb135` | Merge branch 'main' into worktree-agent-afb9ca20dee20a8dc |
| `2f07c839418c9d5e7bf592c61bb962bf4dd6015f` | `031ef6c779a8cd0318e1ac1c0cc123d5e08d03fc1dc9a20b4c06eb3040106b2d` | WIP: Meshtastic reboot-safe settings writes (session and protocol) |
| `1d24a4b2babf658544b8194777018884fcd96a59` | `e33abdbb31fd6df6a3f9da0f2260486206c7f382bb070acf30c6701c95a213df` | MeshCore administration UI (desktop and browser host); loud startup failure |
| `cc4462f028f3d03bcaf1a83b8460d77414c5ee34` | `ced43e3a0af0b020eca560b5e5a5f92f283b39fe518a5715374d38946bf764fc` | Untrack Python bytecode caches |
| `d964cf6637ef6c1288f88c38e2c3f59d42912e45` | `9da727b926c561e915ca3a18c4747429936c4313c70bf6983a3291e8cc1099fb` | desktop: tidy module after protobuf dependency merge |
| `17286366d41719bb905f5f21f3db226f7ac2566b` | `dea2c26a6eeae700458be29c063466ecdf3951bfb6a61cd42e99307fbb503791` | Merge desktop-stack: locked Wails v2.14.0/React build, UI parity, native dialogs, native BLE UI |
| `98dfcda6603f7eeb119f3c23f7f2ee9b492c3a68` | `63250b7c4e456f3715b3f6259d2cc424438091ab4cb6f67bc2bcb51172f05370` | desktop: 0.6.21 Windows evidence (builds, locked build, smoke, restart, native dialogs, Playwright, audit) |
| `f7b87ce72b0b70f9b28a4c6e31802a38be60ef80` | `6dcb32ab85cd162b3c76e8f64439c2f2a7e602a3f17d59f754fcc3277d4f0c41` | desktop: make the UI Automation dialog test robust to slow first dialogs and lost invokes |
| `4c6956ab90f2dac12214831d7121ca7dae75fd29` | `e4e04865ef7dcca7ea104ccdab71aa43143cfe5f231c32b859fa57bdb3844270` | desktop: native Bluetooth UI (scan, select, connect, profiles, error guidance) in React and browser host |
| `b287acb749c8c6a74d9e2ba2ae478614b01134aa` | `35b4893b91198ab337bd10a432c36b07b9a442631fb32d8cba38a4143c3e2c91` | Merge main (native BLE) into desktop worktree |
| `db634e202fe5478860bf0bde8c68943f89a0c52a` | `e00b3b8f9d8b339f3a8cefbaecc07a6713cd751e8910dc5f86320e48389726d4` | desktop: WIP native dialogs, UI parity and smoke before merging main |
| `567828f7af9a2eda74d2616e90a4bfb7c48f4e9a` | `03aa95a69fb433c6ab775f6e24559dc9fbc1dc400ec557205d33db5c12ac288e` | Merge meshcore-admin Go-side integration (routes, long-route timeouts, backups) |
| `65e2b6a391623c8c31f902612fb7e88c672e4f08` | `877a8b75e181390d9a5912f18ff83524eba6d7ab82c3d72c271c162524da365b` | meshcore-admin: Go-side integration of local and remote administration |
| `aabc655c3f81510af2212be56085b1e2e3e4e296` | `7b1c48b2563b3ce600ba0e18ae6422cda4917bdd0f7ea8f9596526f36c7b64c0` | Merge generated-protobufs and meshtastic-config protocol layer |
| `98a9acb92c428fba0776e67736c725d966d4af27` | `b1193538a4508fdc98597b4f54f1692fbf5fb678755fe22ef74146541b0fdc71` | Meshtastic: final check log |
| `6f1f6e70a7d727270949bbc1a3a3d12b3c7e2d79` | `f21fc0a073a87dad9edd96fc539616990d6339f9e5e8050f54078e3e381a43c4` | Meshtastic: evidence logs and verified firmware constants |
| `50fc00de039788d24305795d2f2f05e66239abe7` | `5bd400e2e2607efe7db791a5a1e58813ad397bb0df46da66c8e08125b0a4a28f` | Meshtastic: reference fixtures, fuzzing and configuration matrix |
| `c05102e8f50dc3e90b40656ad99931b91af75711` | `bbc18de7161e52dbf393513d76abc90227f069f1ec1f0a69c3020b336ff5f091` | Meshtastic: pin protobufs v2.7.26, generate Go bindings, migrate codec |
| `094d60c3c689cb8b3798d17d66bc1c0ee8a14a89` | `ad442182d962f7fb9535058cf2d432c07bc2220f7048c9682a209e9cb30d5df1` | Merge meshcore-admin protocol layer (pinned companion-v1.19.0) |
| `b9f87711a39c406915631082260468e947b8d132` | `5a1fe05ece68439a39f5af33c2a97e6727faed971c5b324f8e1f36c177cd04a1` | meshcore-admin: pinned command matrix, local/remote administration, ACK correlation |
| `2a57482134697834c18e010d66fed0994b45cdac` | `f4eff1e2baf3fc0d7a6a8bd4c7577688502081941b52bc696118c65237baa9e9` | Merge native-ble: Go-native Windows BLE transport |
| `802a63ad2799a799c228d73e9d686f73e2e3c289` | `40c8696f01371d4a0403d21538c370a2442411bda3a8b40aba80b045c9f419b0` | native-ble: Go-native Windows BLE transport (ble-native) |
| `ecb4c4fccbce0a1142aa44f96c529c6b94ed6f24` | `834653b4b88e5471ecbf68097d1865f2017ff27e120650760dafaa364250d54f` | Operator-run DPAPI cross-account rejection check |
| `9d7fc7683d83daaac063da69d6a30fa9caf20514` | `a4cdd075979eb112579d06efc2f57465281b9ba8c4e8f2af00251e7a9d923cef` | Ignore Python caches and local agent worktrees |
| `efd6c6615cc5521346b1536ef2ca28c32fb91cbc` | `12d7780e7f96b1d78a7eefebe9191b4c4e2e08cf3c26b9fae1620c3b3dba85ff` | Windows DPAPI key-file and newer-schema rejection tests; Windows host storage evidence |
| `817d1bf5ddd8fb505476eb4e8f7c889304b89b69` | `40804845d4ed3860302ecdb3645566a7c61403aa84540962cb7c4d543710c2b7` | Pin LF line endings |
| `2c75d63166e67fe04c8706557e53afe3693352a6` | `b6b05ad7ec33188868ec81a8be3f071b1a42fcea90cea601134c54bce4a7c14a` | Baseline: MeshBridge 0.6.20 handoff source as received |
