# Changelog

## [0.3.0](https://github.com/tuna-os/tacklebox/compare/v0.2.0...v0.3.0) (2027-01-02)


### Features

* **ddi:** omit enforcing=0 for SELinux-labelled DDI roots ([#580](https://github.com/tuna-os/tacklebox/issues/580)) ([0291d88](https://github.com/tuna-os/tacklebox/commit/0291d882a6ed129dcc76fe541a3d18aaf5f60b65)), refs [#281](https://github.com/tuna-os/tacklebox/issues/281)
* **live:** boot labelled per-env squashfs live entries enforcing ([#584](https://github.com/tuna-os/tacklebox/issues/584)) ([d21bc1b](https://github.com/tuna-os/tacklebox/commit/d21bc1ba1e39dc8ccb5a8e94595bef7fe6b77cc9)), refs [#281](https://github.com/tuna-os/tacklebox/issues/281)
* **live:** label combined squashfs live roots and boot them enforcing ([#585](https://github.com/tuna-os/tacklebox/issues/585)) ([bc07755](https://github.com/tuna-os/tacklebox/commit/bc07755ff5d53a48fb14d5d728cd386d5b4ba7c1))
* **live:** label delta squashfs live roots and boot them enforcing ([#28](https://github.com/tuna-os/tacklebox/issues/28)… ([#587](https://github.com/tuna-os/tacklebox/issues/587)) ([07f1afb](https://github.com/tuna-os/tacklebox/commit/07f1afbacc389d915a666126df7c7b0649216cd9)), refs [#281](https://github.com/tuna-os/tacklebox/issues/281)
* **live:** label offline-store squashfs live roots and boot them enforcing ([#281](https://github.com/tuna-os/tacklebox/issues/281)) ([#589](https://github.com/tuna-os/tacklebox/issues/589)) ([03c704e](https://github.com/tuna-os/tacklebox/commit/03c704e536e998deefb5676cbf7a0b52894c2356))
* **live:** label per-env squashfs live roots via mksquashfs pseudo file and boot enforcing ([#582](https://github.com/tuna-os/tacklebox/issues/582)) ([ea70121](https://github.com/tuna-os/tacklebox/commit/ea7012123eeca5474b8b678c7040981f79e771ef))
* **live:** run labelled live sessions with SELinux enforcing ([#577](https://github.com/tuna-os/tacklebox/issues/577)) ([fe8d30d](https://github.com/tuna-os/tacklebox/commit/fe8d30db098c6870e8a72684647a4ae777c391bc))
* **offline-store:** verify payload layers before packing the store ([#604](https://github.com/tuna-os/tacklebox/issues/604)) ([a8f1f0c](https://github.com/tuna-os/tacklebox/commit/a8f1f0cf92e5b74ff3f576c5ded43836480abd6b))
* **purebuild:** put the installer on sticks of other images, and fix what stopped installs ([#649](https://github.com/tuna-os/tacklebox/issues/649)) ([6a22d82](https://github.com/tuna-os/tacklebox/commit/6a22d825a43053ddafc087691e8665bc155ade6f))


### Bug Fixes

* apply write-medium's device check to build and update ([#578](https://github.com/tuna-os/tacklebox/issues/578)) ([ed57315](https://github.com/tuna-os/tacklebox/commit/ed57315002c858006ef29a73a886d21585af81cd))
* **build:** keep sub-GiB precision in partition sizes and leave room for the GPT ([#655](https://github.com/tuna-os/tacklebox/issues/655)) ([e343314](https://github.com/tuna-os/tacklebox/commit/e3433144e4f89a73c111fc437bd4560c3713e1eb))
* **build:** reject overflowing sizes in parseSize and partition math ([#636](https://github.com/tuna-os/tacklebox/issues/636)) ([9a0c1ac](https://github.com/tuna-os/tacklebox/commit/9a0c1ac10ffa511ba020738ebcefa0c1321677d1))
* **ci:** key build caches on image-ID content hash instead of run_id ([#573](https://github.com/tuna-os/tacklebox/issues/573)) ([4c691db](https://github.com/tuna-os/tacklebox/commit/4c691dbf2bcc10d013cf0df4e95e8a9e64fc9bac)), refs [#571](https://github.com/tuna-os/tacklebox/issues/571)
* **ci:** pass --allow-escape-sequences when cache-report reads job logs ([#671](https://github.com/tuna-os/tacklebox/issues/671)) ([a67110f](https://github.com/tuna-os/tacklebox/commit/a67110f9edee39accb89ae98ebb9a0413b0dd7b5)), refs [#571](https://github.com/tuna-os/tacklebox/issues/571)
* **ci:** prune unused build-cache entries before actions/cache saves ([#572](https://github.com/tuna-os/tacklebox/issues/572)) ([5c8f239](https://github.com/tuna-os/tacklebox/commit/5c8f23915809ea4336b26c659694b61ec6862597)), refs [#571](https://github.com/tuna-os/tacklebox/issues/571)
* **ci:** re-pin X13s initrd fixture to kernel 7.3.7-300.fc45 ([#554](https://github.com/tuna-os/tacklebox/issues/554)) ([c85779f](https://github.com/tuna-os/tacklebox/commit/c85779ff257dcf130612f6e9745b8d1e06aed2e1))
* **ci:** refuse to claim or clean the shared /var/tmp root ([#598](https://github.com/tuna-os/tacklebox/issues/598)) ([cb10f9f](https://github.com/tuna-os/tacklebox/commit/cb10f9f38dbee3fd81aff393b7d58c6e33351e2a))
* **ci:** upload Go coverage to Codecov ([#595](https://github.com/tuna-os/tacklebox/issues/595)) ([e0c9a1e](https://github.com/tuna-os/tacklebox/commit/e0c9a1ebdff1662a5b441ba7992418c286819604))
* **deps:** update all non-major dependencies ([#568](https://github.com/tuna-os/tacklebox/issues/568)) ([0426528](https://github.com/tuna-os/tacklebox/commit/0426528f5c7c1f17323d0f6b8989a803455c6a91))
* **deps:** update all non-major dependencies ([#569](https://github.com/tuna-os/tacklebox/issues/569)) ([712adf2](https://github.com/tuna-os/tacklebox/commit/712adf22454c14dd66732ec8bf7de884a1cf6136))
* **deps:** update github.com/sigstore/protobuf-specs digest to 835da66 ([#537](https://github.com/tuna-os/tacklebox/issues/537)) ([b67ae8a](https://github.com/tuna-os/tacklebox/commit/b67ae8ae2b6f652e782d66f4993b9d19201d1917))
* **deps:** update github.com/sigstore/protobuf-specs digest to bb35572 ([#664](https://github.com/tuna-os/tacklebox/issues/664)) ([e2229f3](https://github.com/tuna-os/tacklebox/commit/e2229f3c3a72c2ce9200e2b7fcd8d36ff09f182a))
* **deps:** update github.com/sigstore/protobuf-specs digest to fd8255b ([#614](https://github.com/tuna-os/tacklebox/issues/614)) ([a5cf5ea](https://github.com/tuna-os/tacklebox/commit/a5cf5ea39d43dc0f867a3732f91fbabe5e732539))
* **deps:** update module github.com/diskfs/go-diskfs to v1.9.5 ([#561](https://github.com/tuna-os/tacklebox/issues/561)) ([478d19a](https://github.com/tuna-os/tacklebox/commit/478d19ad2400249027696f54174dd71541d89712))
* **deps:** update module github.com/ulikunitz/xz to v0.5.18 ([#535](https://github.com/tuna-os/tacklebox/issues/535)) ([8c60782](https://github.com/tuna-os/tacklebox/commit/8c607829f7908a89d45fa5690d2f00db7bb30862))
* **deps:** update module golang.org/x/sys to v0.51.0 ([#564](https://github.com/tuna-os/tacklebox/issues/564)) ([31ce6ff](https://github.com/tuna-os/tacklebox/commit/31ce6ff76d2b007e4d6b30360f094a649f31fc64))
* install update-all systemd units from the binary, not ./src/systemd ([#553](https://github.com/tuna-os/tacklebox/issues/553)) ([8b73645](https://github.com/tuna-os/tacklebox/commit/8b736450f6801d87af5c04cf1f2ba5ccdc8d28fb))
* **live:** emit 0t text xattrs in selinux-pseudo to avoid mksquashfs hex… ([#632](https://github.com/tuna-os/tacklebox/issues/632)) ([a7877b5](https://github.com/tuna-os/tacklebox/commit/a7877b5b582ebab7c92b8083cc441605ef959c89)), refs [#631](https://github.com/tuna-os/tacklebox/issues/631)
* **live:** keep SELinux labels on hardlinked files in labelled squashfs roots ([#661](https://github.com/tuna-os/tacklebox/issues/661)) ([2284b04](https://github.com/tuna-os/tacklebox/commit/2284b040a6c8694de8578ce2ebaeb855ea0b602d))
* **live:** let flatpaks with extra data install in the customize container ([ffbaff0](https://github.com/tuna-os/tacklebox/commit/ffbaff04a7f205829bd96cb8dc4fc7df8784b71e))
* **live:** let flatpaks with extra data install in the customize container ([401e9e4](https://github.com/tuna-os/tacklebox/commit/401e9e4b40a9847d2b3f45459046ba9da9ba4285))
* **live:** make the generator and live root work on initrds without drac… ([#608](https://github.com/tuna-os/tacklebox/issues/608)) ([d5324fb](https://github.com/tuna-os/tacklebox/commit/d5324fb8908b28a51788c0c8043a835f10ef0e45)), refs [#607](https://github.com/tuna-os/tacklebox/issues/607)
* **live:** run flatpak preinstall with a session bus in the customize container ([#540](https://github.com/tuna-os/tacklebox/issues/540)) ([eb13570](https://github.com/tuna-os/tacklebox/commit/eb1357059cd6cee75c4084faa8d8dea289b60ecf))
* **live:** show SELinux labelling output in non-verbose builds ([#628](https://github.com/tuna-os/tacklebox/issues/628)) ([2f57899](https://github.com/tuna-os/tacklebox/commit/2f57899d6fd5923c494fe7597fcd8dae53b32f57)), refs [#627](https://github.com/tuna-os/tacklebox/issues/627)
* **medium:** tighten signer policy for write-medium verification ([#556](https://github.com/tuna-os/tacklebox/issues/556)) ([6c77538](https://github.com/tuna-os/tacklebox/commit/6c77538bc970fc38104e236f80d6c678d115eb2d))
* **medium:** use http for registry refs only on exact loopback hosts ([#637](https://github.com/tuna-os/tacklebox/issues/637)) ([39ceace](https://github.com/tuna-os/tacklebox/commit/39ceace74890bfb578b58468e60b821d0ddb2e23)), refs [#634](https://github.com/tuna-os/tacklebox/issues/634)
* **medium:** validate host, repo and tag in ParseRegistryRef and strip tag from tag@digest refs ([#640](https://github.com/tuna-os/tacklebox/issues/640)) ([75bcb94](https://github.com/tuna-os/tacklebox/commit/75bcb941533cb38fe87b3b2994513eaec505c7c2))
* **oci:** bind a new link-to-link to the inode its target holds ([b938932](https://github.com/tuna-os/tacklebox/commit/b938932f67fc638fd752eb6efe6d057310cc7341))
* **oci:** close layer downloads still in flight when Unpack fails ([#622](https://github.com/tuna-os/tacklebox/issues/622)) ([df45e54](https://github.com/tuna-os/tacklebox/commit/df45e54fa347d6f1a7a7914a474224f8f1b5991e)), refs [#619](https://github.com/tuna-os/tacklebox/issues/619) [#619](https://github.com/tuna-os/tacklebox/issues/619)
* **oci:** keep hardlink inodes when later layers remove or replace the target ([#646](https://github.com/tuna-os/tacklebox/issues/646)) ([b938932](https://github.com/tuna-os/tacklebox/commit/b938932f67fc638fd752eb6efe6d057310cc7341))
* **oci:** keep same-layer entries that precede a whiteout marker ([#616](https://github.com/tuna-os/tacklebox/issues/616)) ([97ca1f7](https://github.com/tuna-os/tacklebox/commit/97ca1f7244e7c0308a823077ab5b410386190df0)), refs [#611](https://github.com/tuna-os/tacklebox/issues/611) [#611](https://github.com/tuna-os/tacklebox/issues/611)
* **oci:** replace directory xattrs when an upper layer re-declares it ([#621](https://github.com/tuna-os/tacklebox/issues/621)) ([7dcbfc0](https://github.com/tuna-os/tacklebox/commit/7dcbfc02d192da9034919c456ab5f660d4806926)), refs [#620](https://github.com/tuna-os/tacklebox/issues/620)
* **offline-store:** verify zstd-compressed payload layers ([#625](https://github.com/tuna-os/tacklebox/issues/625)) ([a75ec16](https://github.com/tuna-os/tacklebox/commit/a75ec16fb3b7434b8f025feb8750a6cd5ee870e7))
* **purebuild:** reject malformed --image refs by using purefs.SplitImage… ([#638](https://github.com/tuna-os/tacklebox/issues/638)) ([d04bda8](https://github.com/tuna-os/tacklebox/commit/d04bda8403aa4520219d890769ec7487944b64ee)), refs [#635](https://github.com/tuna-os/tacklebox/issues/635)
* **purefs:** follow hardlinks so ostree-packed images build ([#648](https://github.com/tuna-os/tacklebox/issues/648)) ([723e2ab](https://github.com/tuna-os/tacklebox/commit/723e2abf18183ec7313312e6d49cd82e26389ed1))
* **purefs:** reject uid, gid and nlink that overflow compact EROFS inode… ([#645](https://github.com/tuna-os/tacklebox/issues/645)) ([baf7ba5](https://github.com/tuna-os/tacklebox/commit/baf7ba565378624e1a22220288359ee6318ad669)), refs [#642](https://github.com/tuna-os/tacklebox/issues/642)
* **recipe:** reject env IDs that would widen privileged deletes ([#656](https://github.com/tuna-os/tacklebox/issues/656)) ([519e02f](https://github.com/tuna-os/tacklebox/commit/519e02f9b2a591df67862d7d98e640f637838a25)), refs [#651](https://github.com/tuna-os/tacklebox/issues/651) [#651](https://github.com/tuna-os/tacklebox/issues/651)
* reject unsupported remora recipe field at build time ([#542](https://github.com/tuna-os/tacklebox/issues/542)) ([75e0d1f](https://github.com/tuna-os/tacklebox/commit/75e0d1fcc99a16351d7830856e395e15ad2b8869))
* **remove:** match BLS entries by exact name so `gnome` does not claim `… ([#623](https://github.com/tuna-os/tacklebox/issues/623)) ([84b7346](https://github.com/tuna-os/tacklebox/commit/84b73460bfb3bb85d6659309eb30169f1a723ef8)), refs [#618](https://github.com/tuna-os/tacklebox/issues/618)
* skip sudo-dependent test when sudo is unusable ([#594](https://github.com/tuna-os/tacklebox/issues/594)) ([d808e19](https://github.com/tuna-os/tacklebox/commit/d808e1905da65ec9fab61a130154d49f9220b86a)), refs [#592](https://github.com/tuna-os/tacklebox/issues/592)
* **update:** remove BLS entries for boot modes dropped from an env ([#654](https://github.com/tuna-os/tacklebox/issues/654)) ([f4e59cb](https://github.com/tuna-os/tacklebox/commit/f4e59cbce0c274ff26988e3a58b56b92c2bcbbad)), refs [#653](https://github.com/tuna-os/tacklebox/issues/653) [#653](https://github.com/tuna-os/tacklebox/issues/653)
* **verify:** check every initrd line in BLS entries ([#668](https://github.com/tuna-os/tacklebox/issues/668)) ([52f12c2](https://github.com/tuna-os/tacklebox/commit/52f12c26e0df85750bf7d67d4a336199281d7420)), refs [#665](https://github.com/tuna-os/tacklebox/issues/665)
* **verify:** fail ISO verification when a BLS entry cannot be read ([#644](https://github.com/tuna-os/tacklebox/issues/644)) ([4ea9f51](https://github.com/tuna-os/tacklebox/commit/4ea9f51567f2c266bdce29a5795c76db9fb7f91b)), refs [#643](https://github.com/tuna-os/tacklebox/issues/643) [#643](https://github.com/tuna-os/tacklebox/issues/643)


### Performance

* **wasm:** buffer output and avoid read-only arena copies ([#576](https://github.com/tuna-os/tacklebox/issues/576)) ([c2ddc71](https://github.com/tuna-os/tacklebox/commit/c2ddc71005654514cabf24477123ca2a2068e8f3))


### Documentation

* add Hive coexistence guidance for non-Hive agents ([#565](https://github.com/tuna-os/tacklebox/issues/565)) ([f0b99ec](https://github.com/tuna-os/tacklebox/commit/f0b99ec2837bce36e1a23787ea9d2fde85bcb2a5))
* add v0.2.1 release notes so the binaries job can publish ([#546](https://github.com/tuna-os/tacklebox/issues/546)) ([ee00a57](https://github.com/tuna-os/tacklebox/commit/ee00a579e7bd6e328f814f48022cc5f6d09fc0cd))
* **ci:** say iso-smoke runs on ubuntu-26.04 ([#663](https://github.com/tuna-os/tacklebox/issues/663)) ([1217a1d](https://github.com/tuna-os/tacklebox/commit/1217a1d52acd2fae4767c5bb73c8fb4e00088326)), refs [#662](https://github.com/tuna-os/tacklebox/issues/662) [#662](https://github.com/tuna-os/tacklebox/issues/662)
* name the just wasm check that lint-test runs on every PR ([#552](https://github.com/tuna-os/tacklebox/issues/552)) ([02e2a82](https://github.com/tuna-os/tacklebox/commit/02e2a8216a3876028f300aa522befaaf40e0ad36)), refs [#551](https://github.com/tuna-os/tacklebox/issues/551)
* **todo:** update the ARM64 ISO section to match the current bootloader… ([#615](https://github.com/tuna-os/tacklebox/issues/615)) ([ad83969](https://github.com/tuna-os/tacklebox/commit/ad83969adf116e3938428767b9b2e6f532519c60)), refs [#613](https://github.com/tuna-os/tacklebox/issues/613)

## [0.2.0](https://github.com/tuna-os/tacklebox/compare/v0.1.1...v0.2.0) (2026-11-30)


### Features

* **erofs:** label the live root from the image's SELinux policy ([#521](https://github.com/tuna-os/tacklebox/issues/521)) ([7d1685c](https://github.com/tuna-os/tacklebox/commit/7d1685cf86a8dd8c47e74d0f7be2044bab812038))
* **liveboot:** build experimental X13s live ISOs with build --x13s-live ([#497](https://github.com/tuna-os/tacklebox/issues/497)) ([1427011](https://github.com/tuna-os/tacklebox/commit/1427011a3d408e778a87ff29184bc0b0cb98e9ab))
* **medium:** real Sigstore verifier and tboxWriteMedium WASM export ([#513](https://github.com/tuna-os/tacklebox/issues/513)) ([9aec91a](https://github.com/tuna-os/tacklebox/commit/9aec91a2cc2c10ef540fea4f85910b721fef84d7))
* **medium:** write-medium fetches, verifies and writes a prepared installer image ([#512](https://github.com/tuna-os/tacklebox/issues/512)) ([88e93bf](https://github.com/tuna-os/tacklebox/commit/88e93bf654942908521379731a7f8cc077dd46ea))


### Bug Fixes

* **ci:** re-pin X13s initrd fixture to kernel 7.3.5-300.fc45 ([#520](https://github.com/tuna-os/tacklebox/issues/520)) ([4d7d0d6](https://github.com/tuna-os/tacklebox/commit/4d7d0d6d332f3336bf68ca211324c68733cb330f))
* **deps:** update github.com/sigstore/protobuf-specs digest to 7eccec1 ([#525](https://github.com/tuna-os/tacklebox/issues/525)) ([f2f5d9f](https://github.com/tuna-os/tacklebox/commit/f2f5d9fc7c3f2d97ad8254298b93be29abb6ef06))
* **deps:** update module github.com/in-toto/attestation to v1.2.0 ([#527](https://github.com/tuna-os/tacklebox/issues/527)) ([4e9338e](https://github.com/tuna-os/tacklebox/commit/4e9338e03a7da97ad584b7fbad19bcca8f245aba))
* **deps:** update module github.com/klauspost/compress to v1.20.5 ([#498](https://github.com/tuna-os/tacklebox/issues/498)) ([533b9e5](https://github.com/tuna-os/tacklebox/commit/533b9e5b0f10ea195029ecc913303c07a046a5fa))
* **deps:** update module github.com/secure-systems-lab/go-securesystemslib to v0.11.1 ([#528](https://github.com/tuna-os/tacklebox/issues/528)) ([b3bed9f](https://github.com/tuna-os/tacklebox/commit/b3bed9f8e5543c1cc581fdb839f4faa250d710c2))
* **deps:** update module github.com/sigstore/sigstore-go to v1.4.1 ([#523](https://github.com/tuna-os/tacklebox/issues/523)) ([8d6c0c0](https://github.com/tuna-os/tacklebox/commit/8d6c0c0dee24a49faefa786facd458a0a71b93ab))
* **deps:** update module github.com/spiffe/go-spiffe/v2 to v2.10.0 ([#533](https://github.com/tuna-os/tacklebox/issues/533)) ([08211da](https://github.com/tuna-os/tacklebox/commit/08211daf81f0576b19286e714b842109f2c5c3d8))
* **deps:** update module github.com/spiffe/go-spiffe/v2 to v2.9.0 ([#529](https://github.com/tuna-os/tacklebox/issues/529)) ([3bd8800](https://github.com/tuna-os/tacklebox/commit/3bd8800f5c51e578025b307f5b57faa6a4c5ba7e))
* **deps:** update module github.com/stretchr/testify to v1.12.1 ([#530](https://github.com/tuna-os/tacklebox/issues/530)) ([c9ffa0d](https://github.com/tuna-os/tacklebox/commit/c9ffa0d6924b0793e835d86d2bcacea6166911cd))
* **deps:** update module google.golang.org/grpc to v1.85.0 ([#532](https://github.com/tuna-os/tacklebox/issues/532)) ([fa26d4a](https://github.com/tuna-os/tacklebox/commit/fa26d4a3998ffd39aacfd1d6db9d3c19d2901b73))
* **liveboot:** accept Fedora's signed shim with its in-file COFF symbol table ([#505](https://github.com/tuna-os/tacklebox/issues/505)) ([453ffb4](https://github.com/tuna-os/tacklebox/commit/453ffb4a9074895b5cc26230b1e374d8a2b436ab))
* **live:** name the live boot entry after the image's os-release ([#506](https://github.com/tuna-os/tacklebox/issues/506)) ([c60ef57](https://github.com/tuna-os/tacklebox/commit/c60ef57683e826f8e323a8aa0218d90a4ce93a2d))
* **live:** stop the X13s initqueue with its reason once the ADSP budget is spent ([#507](https://github.com/tuna-os/tacklebox/issues/507)) ([02e12e8](https://github.com/tuna-os/tacklebox/commit/02e12e8687c5fde78b0c801851216bc278057143))
* share live kargs builder across pure-Go builders ([#519](https://github.com/tuna-os/tacklebox/issues/519)) ([aa306b4](https://github.com/tuna-os/tacklebox/commit/aa306b4dc38f0170f701e875aff58653dc708955))
* **wasm:** keep Sigstore out of the browser engine; pin by digest there ([#534](https://github.com/tuna-os/tacklebox/issues/534)) ([f38e8e4](https://github.com/tuna-os/tacklebox/commit/f38e8e43f972ad284e0275cacda51b67b62d85c9))


### Refactoring

* **build:** run --x13s-live through the build install strategy layer ([#504](https://github.com/tuna-os/tacklebox/issues/504)) ([4e9e632](https://github.com/tuna-os/tacklebox/commit/4e9e632d0201258d154a4ff364c55c61865e37f6)), closes [#501](https://github.com/tuna-os/tacklebox/issues/501)


### Documentation

* add release gate checklist and notes template ([#446](https://github.com/tuna-os/tacklebox/issues/446)) ([fd04946](https://github.com/tuna-os/tacklebox/commit/fd049460288e6c9f16158607b45b89cee8b7273b))
* **readme:** list the experimental --x13s-live build flag ([#500](https://github.com/tuna-os/tacklebox/issues/500)) ([9312b24](https://github.com/tuna-os/tacklebox/commit/9312b24338b689a53f14dc59f28615c4e83273cf))
* **user-guide:** describe where the boot-test scripts write their serial logs ([#495](https://github.com/tuna-os/tacklebox/issues/495)) ([a64cbd3](https://github.com/tuna-os/tacklebox/commit/a64cbd3088292aee09d45039537e80e3f74a7d00)), closes [#494](https://github.com/tuna-os/tacklebox/issues/494)

## [0.1.1](https://github.com/tuna-os/tacklebox/compare/v0.1.0...v0.1.1) (2026-11-17)


### Bug Fixes

* **ci:** use local ./ paths for release-please reusable workflows ([#488](https://github.com/tuna-os/tacklebox/issues/488)) ([26db84d](https://github.com/tuna-os/tacklebox/commit/26db84ddaf5837f1ac3aafd99f08691b91eb9a3e))
* **live:** GNOME autologin on Debian goes in /etc/gdm3/daemon.conf ([#476](https://github.com/tuna-os/tacklebox/issues/476)) ([bf89cf3](https://github.com/tuna-os/tacklebox/commit/bf89cf3669a25bee427623cd042e0dac93415b90))
* **overlay:** carry tbox-live-root in usr/bin so the overlay never shadows merged-usr symlinks ([#480](https://github.com/tuna-os/tacklebox/issues/480)) ([d5dc98a](https://github.com/tuna-os/tacklebox/commit/d5dc98aa402d401e7f89b3613a245b901cdec14a))


### Refactoring

* give the live-media pxeboot layout one owner ([#474](https://github.com/tuna-os/tacklebox/issues/474)) ([413cd6e](https://github.com/tuna-os/tacklebox/commit/413cd6e7f3e230a2428266b5afca011043926813)), closes [#473](https://github.com/tuna-os/tacklebox/issues/473)
* separate build orchestration phases ([#444](https://github.com/tuna-os/tacklebox/issues/444)) ([df5c869](https://github.com/tuna-os/tacklebox/commit/df5c8691c58bef7c95c5958200d86b68258ce6c0))


### Documentation

* document the customize-live command in the user guide ([#471](https://github.com/tuna-os/tacklebox/issues/471)) ([e28649d](https://github.com/tuna-os/tacklebox/commit/e28649daddc3160f44f02357d77ff043cb98590c)), closes [#470](https://github.com/tuna-os/tacklebox/issues/470)
* evaluate offline multi-image installer handoff ([#447](https://github.com/tuna-os/tacklebox/issues/447)) ([6dcef7c](https://github.com/tuna-os/tacklebox/commit/6dcef7ccc187d084405d728fe7ff801bde0b2c3d))
* point the user guide at the live browser builder and its guide ([#481](https://github.com/tuna-os/tacklebox/issues/481)) ([96b1f4e](https://github.com/tuna-os/tacklebox/commit/96b1f4ea86956ed2b258863d62604759b03c01e0))
* **runbooks:** name the tunaOS function that sets the tacklebox image default ([#490](https://github.com/tuna-os/tacklebox/issues/490)) ([fef291d](https://github.com/tuna-os/tacklebox/commit/fef291ded76a24353ea6dabe3bf29a997f708f0e)), closes [#489](https://github.com/tuna-os/tacklebox/issues/489)
* say when the disk smokes and cross-platform smoke skip ([#486](https://github.com/tuna-os/tacklebox/issues/486)) ([19d6492](https://github.com/tuna-os/tacklebox/commit/19d649266cbde48b4d71697d337188466630f152))

## 0.1.0 (2026-11-13)


### Features

* add bazzite-kde and bazzite-gnome split ISOs with workflows ([5c44b7d](https://github.com/tuna-os/tacklebox/commit/5c44b7de687904de236bc5b86bd5c27692438a13))
* add opt-in X13s live preparation primitives ([#389](https://github.com/tuna-os/tacklebox/issues/389)) ([c2d3a2f](https://github.com/tuna-os/tacklebox/commit/c2d3a2fa37ec47f3210f7fff0a059acfe941858c))
* add smoke test for tacklebox add/remove mutation pipeline ([78830e2](https://github.com/tuna-os/tacklebox/commit/78830e2870c12e42479c6a8104cb208b836dcb22))
* automate versioned releases with release-please and GoReleaser ([#411](https://github.com/tuna-os/tacklebox/issues/411)) ([af76351](https://github.com/tuna-os/tacklebox/commit/af763516bbff30ff8f1b4fff19bb29194649ee91))
* **bazzite-aio:** add Bazzite All-In-One recipe and workflow ([0b09b64](https://github.com/tuna-os/tacklebox/commit/0b09b642677535f8f6d895dc698f6f72d97117cd))
* bind observed source coordinates to actual resolution ([2066cb6](https://github.com/tuna-os/tacklebox/commit/2066cb62e59c367f56c6ac757c7873776c4e6b95))
* bind observed source coordinates to actual resolution ([c9a4b60](https://github.com/tuna-os/tacklebox/commit/c9a4b606d28ad46e3d370c93e3cf5dfae9cf3937))
* **boot:** devicetree in live entries and per-environment kargs.d ([#428](https://github.com/tuna-os/tacklebox/issues/428)) ([4b307e7](https://github.com/tuna-os/tacklebox/commit/4b307e7f9b9f12fa48ea34d825add4c22675c824))
* build-time provisioning of update tools and recipe ([d9bccb6](https://github.com/tuna-os/tacklebox/commit/d9bccb6d68e9c8843fbbc801e68e84f9d943227a))
* **cli:** tacklebox customize-live — one definition of the live payload ([#149](https://github.com/tuna-os/tacklebox/issues/149)) ([719d6af](https://github.com/tuna-os/tacklebox/commit/719d6afccd68887917b730bca5d3cceeddb73268))
* complete multi-backend support, shared persistence, and XZ compression ([cfcc562](https://github.com/tuna-os/tacklebox/commit/cfcc5625d5a9b2d4433c34b36e8b6afd4c00319b))
* DDI input mode — live ISO from mkosi/sysupdate split artifacts ([#173](https://github.com/tuna-os/tacklebox/issues/173)) ([e0ae50e](https://github.com/tuna-os/tacklebox/commit/e0ae50ea366ea8f454293b188379d6e372066e85))
* distro-neutral tbox-live dracut module + delta dedup layout ([#91](https://github.com/tuna-os/tacklebox/issues/91)) ([86da45b](https://github.com/tuna-os/tacklebox/commit/86da45b29a8d7ade640ef669ac18100659347903))
* initial release of Tacklebox multi-boot orchestrator ([91e61b5](https://github.com/tuna-os/tacklebox/commit/91e61b545594220fa385a02d39a1d6c8b4486ff1))
* **install:** TBOX_CUSTOMIZE_NETWORK escape hatch for the customize container ([#152](https://github.com/tuna-os/tacklebox/issues/152)) ([4e8cca9](https://github.com/tuna-os/tacklebox/commit/4e8cca9f0ab7870292ad55b6edb16aec21658923))
* integrate remora package/config layering into ISO build path ([#185](https://github.com/tuna-os/tacklebox/issues/185)) ([2866998](https://github.com/tuna-os/tacklebox/commit/28669987edd19343c000c398a602f53d5bd95560))
* IsoTarget — UEFI-bootable .iso output (PLAN-merge steps 2+3+4) ([fac7ce0](https://github.com/tuna-os/tacklebox/commit/fac7ce0e27fe153a90509ff3e71896997df4bf8e))
* live_customize recipe hook for pre-squash live-environment setup ([#89](https://github.com/tuna-os/tacklebox/issues/89)) ([9a72879](https://github.com/tuna-os/tacklebox/commit/9a728796d673765e3dfd72b63021fb8d283fb583))
* **live:** bake the image's own flatpak preinstall.d set into live ISOs ([#331](https://github.com/tuna-os/tacklebox/issues/331)) ([42b3fa8](https://github.com/tuna-os/tacklebox/commit/42b3fa866dc1754d0fe5321fbc2eea0a2bab58fd))
* **live:** selectable squashfs compressor; fail fast when the rootfs will not mount ([#337](https://github.com/tuna-os/tacklebox/issues/337)) ([872d493](https://github.com/tuna-os/tacklebox/commit/872d4939be7e86956e4dab99bd88ae8163357c79))
* multi-image ISO improvements — initramfs prep, cross-env dedup, ISO CI + PoC/R2 ([4d4368d](https://github.com/tuna-os/tacklebox/commit/4d4368da44e43b76c3c87e802e6f67502173406f))
* multi-image ISO improvements — initramfs prep, cross-env dedup, ISO CI + PoC/R2 ([af9969a](https://github.com/tuna-os/tacklebox/commit/af9969afddd1d066b6629e06670f39701e881499))
* multi-ISO scale test, default_boot ordering, recipe-gen ([6901b13](https://github.com/tuna-os/tacklebox/commit/6901b135b510e4fe46c7be1bb8661c0b17ba3d19))
* **observed:** report verified consumed config and deployed installer facts ([#440](https://github.com/tuna-os/tacklebox/issues/440)) ([ff59185](https://github.com/tuna-os/tacklebox/commit/ff5918521a77f8ee44bec5730a181376678b7890))
* offline_payloads — integrated containers-storage squashfs store ([1821c9f](https://github.com/tuna-os/tacklebox/commit/1821c9f51aee575c92d4ef518b23e6cecf0047d8))
* **offline-store:** support canonical payload refs ([#94](https://github.com/tuna-os/tacklebox/issues/94)) ([320a1a4](https://github.com/tuna-os/tacklebox/commit/320a1a459511b9d056d67e9301ec5fed02858f44))
* parallelize iso-smoke boots + add offline store smoke ([12e0bcf](https://github.com/tuna-os/tacklebox/commit/12e0bcfb7094667930bd12649b76d06b5d822653))
* publish tacklebox as a container image on ghcr.io ([#1](https://github.com/tuna-os/tacklebox/issues/1)) ([9a77af8](https://github.com/tuna-os/tacklebox/commit/9a77af80258cf68ccf4103d307c6ffa0f55fbc48))
* **purebuild:** --overlay flag and ship purebuild in the tool image ([#325](https://github.com/tuna-os/tacklebox/issues/325)) ([dcdaea7](https://github.com/tuna-os/tacklebox/commit/dcdaea7c72df8e696be312c7f0b1ab8b319bb508))
* **purefs:** bake the TUNAOS_LIVE_READY marker into every built image ([#176](https://github.com/tuna-os/tacklebox/issues/176)) ([de25546](https://github.com/tuna-os/tacklebox/commit/de25546584d333c2cbc307c9e5e10a49b2545e37))
* **purefs:** emit deduped store-form offline media receipt ([#455](https://github.com/tuna-os/tacklebox/issues/455)) ([365b1df](https://github.com/tuna-os/tacklebox/commit/365b1df3560830ea1d410f68fc49892255a36e0d))
* **purefs:** generic tbox-live-ready.service with configurable marker ([#177](https://github.com/tuna-os/tacklebox/issues/177)) ([db6ef71](https://github.com/tuna-os/tacklebox/commit/db6ef71c3490f66b33ac9a4cf3606849f75e8d76))
* **purefs:** lift the live-overlay graft into shared code ([#148](https://github.com/tuna-os/tacklebox/issues/148)) ([d6b339b](https://github.com/tuna-os/tacklebox/commit/d6b339b520aead30c8bb6155738f038cee3c73ac))
* **purefs:** second boot chain — bootupd shim+GRUB for images without systemd-boot ([#171](https://github.com/tuna-os/tacklebox/issues/171)) ([8c1045f](https://github.com/tuna-os/tacklebox/commit/8c1045fd6ef3050da53d6784dab81b3f774e44ed))
* **purefs:** write live-source.json from the inputs the engine actually used ([#427](https://github.com/tuna-os/tacklebox/issues/427)) ([3523852](https://github.com/tuna-os/tacklebox/commit/35238529c8d2f94b2cbc88c0b659970b0cca9485))
* **purefs:** write multi-extent ISO9660 so files over 4 GiB work ([#160](https://github.com/tuna-os/tacklebox/issues/160)) ([3e90848](https://github.com/tuna-os/tacklebox/commit/3e908489a4d49c40b34f959d24db49cd114a8998))
* **recipe:** "kargs" — extra kernel arguments on every generated BLS entry ([cb4481c](https://github.com/tuna-os/tacklebox/commit/cb4481c2a8e8bf8319c9fca89fc47caa109e4a4e))
* reclaim source images during offline store builds ([dd5b29b](https://github.com/tuna-os/tacklebox/commit/dd5b29b2f46aeda539ba447f6884218926788080))
* return operation-scoped browser build observations ([b2c917d](https://github.com/tuna-os/tacklebox/commit/b2c917d7e896d49d095daefe6a812beb9d4398d6))
* return operation-scoped browser build observations ([acf0abe](https://github.com/tuna-os/tacklebox/commit/acf0abe2e47f16e4b6d0ab089f795f5f414a2f7b)), closes [#386](https://github.com/tuna-os/tacklebox/issues/386)
* shared BuildRequest, exact platform selection, stall repair, offline OCI layout embedding ([d3070b5](https://github.com/tuna-os/tacklebox/commit/d3070b525bf1b812b81c22d32c8d51199eaa2e53))
* single-context execution — run as root when root, drop only on request ([e34eeb6](https://github.com/tuna-os/tacklebox/commit/e34eeb6db792f659ce35f61a352cb6257d48d277))
* support explicit backend specification in recipes ([1dc097a](https://github.com/tuna-os/tacklebox/commit/1dc097ab9d953298a8d8872563ed4e31c51f6c7a))
* tacklebox add / remove — in-place env mutation ([d5f9e51](https://github.com/tuna-os/tacklebox/commit/d5f9e51695045c3ed15cf33cd03676427c7e144d))
* tacklebox status — show installed envs and deployments ([9733f52](https://github.com/tuna-os/tacklebox/commit/9733f520491e714c71dbe0e473e41377f85ca29c))
* tacklebox verify — sanity-check built artifacts ([c99270b](https://github.com/tuna-os/tacklebox/commit/c99270b16727b11e6d5da4a3e401e7f78ffe9af8))
* USB pre-flight unmount + tacklebox update command ([b376f9a](https://github.com/tuna-os/tacklebox/commit/b376f9aa8452871d582d33b9f532514e5d4b661c))


### Bug Fixes

* add retry loop for Quay CDN blob download failures ([b436d64](https://github.com/tuna-os/tacklebox/commit/b436d64d750bda5e8fea5ff158255f69bc4583e4))
* add status check after add in verify-smoke ([2f1d47b](https://github.com/tuna-os/tacklebox/commit/2f1d47b743fc4c972da10f62288bd9ad714b6989))
* bind final offline frontend recipe after native overlays ([bf77551](https://github.com/tuna-os/tacklebox/commit/bf775517470f539f1a90085dbd6649d041d56c88))
* bootc cross-env collision + shellcheck SC2154 on dracut module ([50c32fc](https://github.com/tuna-os/tacklebox/commit/50c32fca0cfe15ee1f1eec450b5a07c974af9434))
* **bootloader:** source bootloader from image ([#329](https://github.com/tuna-os/tacklebox/issues/329)) ([5a62f77](https://github.com/tuna-os/tacklebox/commit/5a62f7774a7bd2324a8e46eddbaac8367f715560))
* **build:** serial retry after the parallel pre-pull wave ([#103](https://github.com/tuna-os/tacklebox/issues/103)) ([a105d6d](https://github.com/tuna-os/tacklebox/commit/a105d6d3e64eef6736cf0d24e083ae51e2f6ac92))
* chmod 0666/0777 temp files so unshare user can write them ([3fa4027](https://github.com/tuna-os/tacklebox/commit/3fa4027aff59bdfa1e5f67654a98dc3103a99301))
* chmod 0777 offline store scratch dirs for SUDO_USER write access ([f22102e](https://github.com/tuna-os/tacklebox/commit/f22102eb139ccd50a72dfb29f47979ecf1ed79e2))
* **ci:** boot smoke — pass a v3-capable QEMU CPU model under KVM ([9136e20](https://github.com/tuna-os/tacklebox/commit/9136e20484048b73b1a6a7a8be9330c60c0c6b4d))
* **ci:** boot smoke — pass a v3-capable QEMU CPU model under KVM ([041d306](https://github.com/tuna-os/tacklebox/commit/041d3064319e77b4abac9347f0e7661d2513cc5d))
* **ci:** iso-smoke on RunsOn + k8s-file logging — podman 5.8.4 wedge resolved ([#235](https://github.com/tuna-os/tacklebox/issues/235)) ([f3dd168](https://github.com/tuna-os/tacklebox/commit/f3dd168bf15b235b554e497e7192a64a6563c4a4))
* **ci:** preserve verdicts for non-PR workflow runs ([#398](https://github.com/tuna-os/tacklebox/issues/398)) ([b94d747](https://github.com/tuna-os/tacklebox/commit/b94d747415dfbfa271c0753d52ef34faf0b27362))
* **ci:** raise poc-artifacts commit timeout, add size/timing diagnostics ([#334](https://github.com/tuna-os/tacklebox/issues/334)) ([5554d1f](https://github.com/tuna-os/tacklebox/commit/5554d1f86c47250eacf243420d001b4b16e640b5))
* **ci:** replace obsolete RunsOn ISO smoke runner ([d249e4c](https://github.com/tuna-os/tacklebox/commit/d249e4c6ee3547d9a3776292e7e0457b048a4e59))
* **ci:** retry Kubic key fetch and apt index update ([#396](https://github.com/tuna-os/tacklebox/issues/396)) ([df0318a](https://github.com/tuna-os/tacklebox/commit/df0318a112a3c1b41aca0408cb68cda3bb99bb4a))
* **ci:** run ISO smoke on standard GitHub hosted Ubuntu ([f22dca1](https://github.com/tuna-os/tacklebox/commit/f22dca1ea3b140a8e7b95b719262e5d6561dce95))
* **ci:** set top-level workflow permissions ([#407](https://github.com/tuna-os/tacklebox/issues/407)) ([6fb96e8](https://github.com/tuna-os/tacklebox/commit/6fb96e85ef59535001e617c3abe0576c212fd36b))
* compare large DDI release versions safely ([#188](https://github.com/tuna-os/tacklebox/issues/188)) ([e764681](https://github.com/tuna-os/tacklebox/commit/e764681bff55d1e6fb6534ed7780bfe52cc81dbf))
* **customize:** make commit timeout configurable ([#300](https://github.com/tuna-os/tacklebox/issues/300)) ([ae93e9b](https://github.com/tuna-os/tacklebox/commit/ae93e9b5bacef49746cb1b08dc805c3149d7c9c8))
* **customize:** stream script output, bound the container, and mark each script (tunaOS[#1772](https://github.com/tuna-os/tacklebox/issues/1772)) ([#230](https://github.com/tuna-os/tacklebox/issues/230)) ([dca2b63](https://github.com/tuna-os/tacklebox/commit/dca2b63c1c647dca46d2866eb8dcb8864e4ab0b0))
* **customize:** stream the post-customize commit and mark it ([#231](https://github.com/tuna-os/tacklebox/issues/231)) ([e17be13](https://github.com/tuna-os/tacklebox/commit/e17be13b1a7ac72459e2f61df87ea3ece6ca23c3))
* **deps:** update module github.com/diskfs/go-diskfs to v1.9.4 ([#117](https://github.com/tuna-os/tacklebox/issues/117)) ([8785abe](https://github.com/tuna-os/tacklebox/commit/8785abee9d14c386bf76464790961b73aefa7377))
* **deps:** update module github.com/klauspost/compress to v1.19.1 ([#136](https://github.com/tuna-os/tacklebox/issues/136)) ([7ce0e51](https://github.com/tuna-os/tacklebox/commit/7ce0e51527cdc5790ed0ed9c0925d14db03a97b0))
* **deps:** update module github.com/klauspost/compress to v1.19.2 ([#175](https://github.com/tuna-os/tacklebox/issues/175)) ([07da162](https://github.com/tuna-os/tacklebox/commit/07da1620507f5f72c287d4ca80862325a13aa437))
* **deps:** update module github.com/klauspost/compress to v1.20.1 ([#333](https://github.com/tuna-os/tacklebox/issues/333)) ([f698b36](https://github.com/tuna-os/tacklebox/commit/f698b36a7c29e3b3f129178182c05ace301921a3))
* **deps:** update module github.com/klauspost/compress to v1.20.3 ([#369](https://github.com/tuna-os/tacklebox/issues/369)) ([8e948f4](https://github.com/tuna-os/tacklebox/commit/8e948f429e4896cd1dceb76c7412ea21feb1bf72))
* **deps:** update module github.com/klauspost/compress to v1.20.4 ([#456](https://github.com/tuna-os/tacklebox/issues/456)) ([ca5b98a](https://github.com/tuna-os/tacklebox/commit/ca5b98a0b4e63b940604712854ad6b277d9de295))
* **deps:** update module github.com/ulikunitz/xz to v0.5.16 ([#181](https://github.com/tuna-os/tacklebox/issues/181)) ([560a12d](https://github.com/tuna-os/tacklebox/commit/560a12d46322c726aab7d145c2958aaf1a093d1c))
* **deps:** update module github.com/ulikunitz/xz to v0.5.17 ([#323](https://github.com/tuna-os/tacklebox/issues/323)) ([eda0f74](https://github.com/tuna-os/tacklebox/commit/eda0f74ef8c2f278be27d4af8717f61e1f7ae573))
* **deps:** update module golang.org/x/sys to v0.47.0 ([#121](https://github.com/tuna-os/tacklebox/issues/121)) ([bcaacdb](https://github.com/tuna-os/tacklebox/commit/bcaacdb0bd71d81b5d6c6a53d0dd69877981022d))
* **deps:** update module golang.org/x/sys to v0.48.0 ([#304](https://github.com/tuna-os/tacklebox/issues/304)) ([8e92b8c](https://github.com/tuna-os/tacklebox/commit/8e92b8c27e2ca458758db3691a14cfb9effe8a33))
* **deps:** update module golang.org/x/sys to v0.49.0 ([#358](https://github.com/tuna-os/tacklebox/issues/358)) ([8e7002a](https://github.com/tuna-os/tacklebox/commit/8e7002aef75316313669e1e019406887d097e814))
* **deps:** update module golang.org/x/sys to v0.50.0 ([#457](https://github.com/tuna-os/tacklebox/issues/457)) ([b934a18](https://github.com/tuna-os/tacklebox/commit/b934a18046a0e2bc3c02664cbfc40991ad53b585))
* enforce expected digest for direct OCI manifests ([4dbcf5d](https://github.com/tuna-os/tacklebox/commit/4dbcf5d29790e3ed1aa1b182ddd7dfe6279a60f0))
* enforce expected digest for direct OCI manifests ([c9d65de](https://github.com/tuna-os/tacklebox/commit/c9d65de5169cef6fb5022f68c601346b9d5f885c)), closes [#384](https://github.com/tuna-os/tacklebox/issues/384)
* explicit os.Chmod(0777) on offline store dirs after MkdirAll ([0391e7a](https://github.com/tuna-os/tacklebox/commit/0391e7ad9232185d39d4375fb60e348b88bb4afb))
* ext4 inode exhaustion + tbox-root ordering vs ostree-prepare-root ([dc6133f](https://github.com/tuna-os/tacklebox/commit/dc6133f82287402d7415821b3051b3b8465f237d))
* finalize bound offline frontend recipes after overlays ([77d5a20](https://github.com/tuna-os/tacklebox/commit/77d5a2039ead0c5db8a479d5bf502782d266d6b4))
* harden live build for Fedora-bootc images and small /tmp hosts ([#324](https://github.com/tuna-os/tacklebox/issues/324)) ([cd31821](https://github.com/tuna-os/tacklebox/commit/cd31821dc5b16d7a46fea0f676967313ef78638c))
* **initramfs:** mount host's 90dmsquash-live module into rebuild container ([5b29fdc](https://github.com/tuna-os/tacklebox/commit/5b29fdc4b90c277c64a12e83d8a4d2658d8c7390))
* **initramfs:** mount host's img-lib module into container during initramfs rebuild ([d9fc2cd](https://github.com/tuna-os/tacklebox/commit/d9fc2cdc2ae9dd39183d7461a1b237472e718866))
* **install:** customize cache key missed sourced sibling scripts ([#153](https://github.com/tuna-os/tacklebox/issues/153)) ([36ae6d6](https://github.com/tuna-os/tacklebox/commit/36ae6d65d142e2a5110415a74167282b8621625b))
* integration test go build target ([1dbadfa](https://github.com/tuna-os/tacklebox/commit/1dbadfa62c7abda1d0634550c27d884aa5ece0cd))
* isolate container build staging from other local users ([#395](https://github.com/tuna-os/tacklebox/issues/395)) ([1036665](https://github.com/tuna-os/tacklebox/commit/103666562bd3c1fbf8d3d6e4b646f39a82a977e2))
* IsoTarget chown output to SUDO_USER so xz works without sudo ([4ebd7a5](https://github.com/tuna-os/tacklebox/commit/4ebd7a5fcf235f6a516811366673e6adc32c4767))
* kernel selection skips +debug kernels and errors usefully on missing initramfs ([3b45982](https://github.com/tuna-os/tacklebox/commit/3b4598273efb2f71d17515947e442f0e6b26a6c5))
* **live:** disable screen lock for the passwordless live user (browser path) ([#144](https://github.com/tuna-os/tacklebox/issues/144)) ([e1daf9c](https://github.com/tuna-os/tacklebox/commit/e1daf9cc23102fc97d289f3e17fbedd45d612f31))
* **live:** drop invalid greetd 'type=login_manager' — breaks niri/cosmic live autologin ([#105](https://github.com/tuna-os/tacklebox/issues/105)) ([ab8b3ea](https://github.com/tuna-os/tacklebox/commit/ab8b3ea5630ccd8276ab9688f54e761cb5bd95a9))
* **live:** escape spaces in CDLABEL kargs — space split the cmdline and hung every spaced-label live boot ([#100](https://github.com/tuna-os/tacklebox/issues/100)) ([18a2eb1](https://github.com/tuna-os/tacklebox/commit/18a2eb16c9ced6869ea41dc395d72b7d31eb3ad4))
* **live:** write DM autologin in the pure-Go path — browser ISOs stuck at greeter ([#143](https://github.com/tuna-os/tacklebox/issues/143)) ([a423c14](https://github.com/tuna-os/tacklebox/commit/a423c14c1299121cc512d5bcb8c0ebee5ba2864f))
* **oci:** bound the blob reopen, so a resume cannot hang in the resume ([#165](https://github.com/tuna-os/tacklebox/issues/165)) ([73a672c](https://github.com/tuna-os/tacklebox/commit/73a672c6e63fb2ca49d6918db0ef48d5c6042c56))
* **oci:** invalidate bearer token on all HTTP errors and non-200/206 status codes ([#170](https://github.com/tuna-os/tacklebox/issues/170)) ([74264fb](https://github.com/tuna-os/tacklebox/commit/74264fb6522e37d5f441eadc776be0fbe1e1d277))
* **oci:** resume a stalled layer download instead of hanging forever ([#157](https://github.com/tuna-os/tacklebox/issues/157)) ([45e99f8](https://github.com/tuna-os/tacklebox/commit/45e99f8215a775404a11c75f05e1221712737e8a))
* **oci:** retry layer reopen with backoff and invalidate token on range stall ([#168](https://github.com/tuna-os/tacklebox/issues/168)) ([#169](https://github.com/tuna-os/tacklebox/issues/169)) ([27864a6](https://github.com/tuna-os/tacklebox/commit/27864a6a6858ff5c0d1a283120710c2590736428))
* **oci:** verify complete layer streams after tar EOF ([4342226](https://github.com/tuna-os/tacklebox/commit/434222641914ac041a2bb31318aaf0871e1fe095))
* **oci:** verify complete layer streams after tar EOF ([5a50d2f](https://github.com/tuna-os/tacklebox/commit/5a50d2ffd2ee11f923e16c7ca147dea4fe4facc4))
* **offline-store:** honor shared_store.compression for the store squashfs ([#336](https://github.com/tuna-os/tacklebox/issues/336)) ([c1612bf](https://github.com/tuna-os/tacklebox/commit/c1612bf6f1412bb3abe90002dd52d9977df277e2))
* **offline-store:** store digest-pinned payloads under a tag ([#335](https://github.com/tuna-os/tacklebox/issues/335)) ([8660cbc](https://github.com/tuna-os/tacklebox/commit/8660cbca296a1598ef0ca71c379e044895251cfc))
* **overlay:** refuse overlays whose two base bindings disagree ([#426](https://github.com/tuna-os/tacklebox/issues/426)) ([328db07](https://github.com/tuna-os/tacklebox/commit/328db075a83fc20ad3f0b2f4e79652909f9c870b))
* **overlay:** verify the selected base before fetching or grafting layers ([#425](https://github.com/tuna-os/tacklebox/issues/425)) ([a9a744e](https://github.com/tuna-os/tacklebox/commit/a9a744e95f296df13d61433f142a81f528935214))
* **purebuild:** declare the initrd size of the file it actually streams ([#164](https://github.com/tuna-os/tacklebox/issues/164)) ([1cea344](https://github.com/tuna-os/tacklebox/commit/1cea3440c01b00792db47adf3f50b7a6d94506b0))
* **purefs:** bind offline manifest descriptor to retained size ([86e47c5](https://github.com/tuna-os/tacklebox/commit/86e47c58c9513459284ac2d7178553d4a6e23085))
* **purefs:** bind offline manifest descriptor to retained size ([ceee3e6](https://github.com/tuna-os/tacklebox/commit/ceee3e661a6bc4777c7626bc3c23a9e6d053394b))
* **purefs:** browser ISOs hit the same kde/xfce autologin bugs as CI ([#150](https://github.com/tuna-os/tacklebox/issues/150)) ([fad3688](https://github.com/tuna-os/tacklebox/commit/fad36887c5bbfaa6e7de28f6d30c2da5ae25ed6e))
* **purefs:** build a pinned BuildRequest from its pinned digest ([#452](https://github.com/tuna-os/tacklebox/issues/452)) ([a0ded94](https://github.com/tuna-os/tacklebox/commit/a0ded94ac8f2cefbe1f3cf210a3198d71905802b))
* **purefs:** KDE autologin targets PlasmaLogin, not just SDDM ([#147](https://github.com/tuna-os/tacklebox/issues/147)) ([904e7cb](https://github.com/tuna-os/tacklebox/commit/904e7cb6b30f0718f44562d6a1bb7526113a6765))
* **purefs:** resolve hardlinks in boot-chain detection — aurora's shim is a hardlink farm ([#174](https://github.com/tuna-os/tacklebox/issues/174)) ([f629d9a](https://github.com/tuna-os/tacklebox/commit/f629d9ae8c469252c04e9f861b5bb856fb267306))
* **purefs:** restore xfwl4 as the preferred xfce compositor ([#151](https://github.com/tuna-os/tacklebox/issues/151)) ([1478c88](https://github.com/tuna-os/tacklebox/commit/1478c88b86dd3406fc634c6d48b3f18cf4739ce5))
* rd.live.overlay.size=8192 in live ISO kernel cmdline ([575a40f](https://github.com/tuna-os/tacklebox/commit/575a40ffe1c66ca6964fc7a6427d0860b45c68be))
* remove duplicate org preset entry in renovate.json ([#365](https://github.com/tuna-os/tacklebox/issues/365)) ([5dfe4ed](https://github.com/tuna-os/tacklebox/commit/5dfe4ed754f6b222b8317e72cb1dbc9f76ac05b2))
* replace invalid packageRules ignore with enabled: false ([#213](https://github.com/tuna-os/tacklebox/issues/213)) ([#220](https://github.com/tuna-os/tacklebox/issues/220)) ([596d761](https://github.com/tuna-os/tacklebox/commit/596d761d66d63527df99d16d5e18fc84ef3c14f4))
* retain exact WASM byte counts and extend runtime coverage ([d75639d](https://github.com/tuna-os/tacklebox/commit/d75639d91f8ba1129e1907496ab814f57d768566))
* **runner:** unify stderr tail truncation in outputImpl to 400 chars ([#196](https://github.com/tuna-os/tacklebox/issues/196)) ([#214](https://github.com/tuna-os/tacklebox/issues/214)) ([9d81ff1](https://github.com/tuna-os/tacklebox/commit/9d81ff1c0c3a2e58314645efbde991850c3c2a2a))
* **security:** disclose permissive SELinux on live media ([#445](https://github.com/tuna-os/tacklebox/issues/445)) ([f6b30c5](https://github.com/tuna-os/tacklebox/commit/f6b30c5303bc1b751f05792fdafa0b0f2d722997))
* **security:** pin mutable GitHub Actions tags to immutable SHAs ([#332](https://github.com/tuna-os/tacklebox/issues/332)) ([4a76f47](https://github.com/tuna-os/tacklebox/commit/4a76f47db0513857fa6d969482030dce2acd6ff6))
* **security:** pin shared STE workflow reference to immutable commit SHA ([#405](https://github.com/tuna-os/tacklebox/issues/405)) ([7b20f3b](https://github.com/tuna-os/tacklebox/commit/7b20f3bbcd647fb5b9688572c3d9232b2650ceb8))
* shellcheck warnings in test-boot.sh ([db03d18](https://github.com/tuna-os/tacklebox/commit/db03d181ee3e97752341f8aefe3c96cf5378296a))
* smoke test fixture mismatch + verify squashfs existence check ([fc6ccf3](https://github.com/tuna-os/tacklebox/commit/fc6ccf332960e16f4527fadd0de311a290a0cf5b))
* Stage 4 OVMF paths for Ubuntu CI ([5377da8](https://github.com/tuna-os/tacklebox/commit/5377da8df537ae239ad94352d73f7829be3847fa))
* SUDO_USER-aware podman prefix — no hardcoded usernames ([b575484](https://github.com/tuna-os/tacklebox/commit/b575484192a1dbca6397923ab0f3b675d328fb38))
* tacklebox status image support and CI update ([3144566](https://github.com/tuna-os/tacklebox/commit/31445669c274efe2c1cbb74f6dda2fe77ff7e27d))
* **tbox-live:** create the dracut hook dirs before queueing into them ([6721ec3](https://github.com/tuna-os/tacklebox/commit/6721ec30038128fdb6ce42cb1fe141c1bdf7e9b4))
* **tbox-live:** device path via file — initqueue argv re-parse eats backslash escapes ([#101](https://github.com/tuna-os/tacklebox/issues/101)) ([04f3c62](https://github.com/tuna-os/tacklebox/commit/04f3c6251062c489f807e6ba1cf8da4450c50264))
* **tbox-live:** order the live root through a unit, not the queue mechanism ([4fa6041](https://github.com/tuna-os/tacklebox/commit/4fa604115dfa2e6356c68bde85a191c6620ebea1))
* **tbox-live:** pick the queue mechanism by what is writable, not what exists ([ee9e9ed](https://github.com/tuna-os/tacklebox/commit/ee9e9eda4052f295d1084722e51424eef7e61203))
* **tbox-live:** set exec bits on dracut module scripts — generator was silently skipped ([#96](https://github.com/tuna-os/tacklebox/issues/96)) ([b8175c5](https://github.com/tuna-os/tacklebox/commit/b8175c5d1dadb46d9c74daaa69fa3fb8c118bedd))
* **tbwasm:** propagate a real live-overlay failure instead of swallowing it ([#328](https://github.com/tuna-os/tacklebox/issues/328)) ([cb501ee](https://github.com/tuna-os/tacklebox/commit/cb501eec4600d0abfc35a9fc5556e1c991e1eb2b))
* treat same-image ostree commit collisions as info, not failure ([cd0a947](https://github.com/tuna-os/tacklebox/commit/cd0a947e364a34170fcccbe0be22ffdca5d3cd04))
* use podman unshare instead of sudo podman for container operations ([d3c0c3e](https://github.com/tuna-os/tacklebox/commit/d3c0c3eebb5c7d839c9e7cb10c15c90759249a1b))
* **verify:** skip hashing combined.rootfs.sfs in combined-squashfs layout ([c548c6f](https://github.com/tuna-os/tacklebox/commit/c548c6ffbfaf427101438b8298f8145716671146))
* **wasm:** reuse the OPFS copy scratch instead of allocating per file ([#163](https://github.com/tuna-os/tacklebox/issues/163)) ([fd95174](https://github.com/tuna-os/tacklebox/commit/fd95174432b854a6135600b6c321b3ef01b4bc2d))
* **wasm:** stream the live-overlay unpack to OPFS — clears the wasm32 4 GiB ceiling ([#156](https://github.com/tuna-os/tacklebox/issues/156)) ([#162](https://github.com/tuna-os/tacklebox/issues/162)) ([8d8ba42](https://github.com/tuna-os/tacklebox/commit/8d8ba429444770d76b38dada14af92d74f6932b9))
* **workflow:** increase bazzite-aio timeout to 150m for large R2 upload ([5d49db2](https://github.com/tuna-os/tacklebox/commit/5d49db2b0987f02e06b18704fa4c373625438698))
* **workflow:** split build intermediates (/var/tmp/tbx) from ISO output (/mnt/iso-out); enable large-packages cleanup ([b165bc7](https://github.com/tuna-os/tacklebox/commit/b165bc743d2014187a5e1ec633221d2db0d40ce1))
* **workflow:** use /var/tmp/tbx instead of /mnt/tbx for disk space headroom ([87706a5](https://github.com/tuna-os/tacklebox/commit/87706a59d18ca9edad12c46cb7c5ae940d60b1d8))


### Performance

* **oci:** deepen the layer fetch pipeline; parallelize UnpackOnto ([#146](https://github.com/tuna-os/tacklebox/issues/146)) ([de0dc48](https://github.com/tuna-os/tacklebox/commit/de0dc489b72425ae5f9a89ee673f3e97b3ec9281))


### Refactoring

* extract Target interface + BlockTarget (PLAN-merge step 1) ([0b27c37](https://github.com/tuna-os/tacklebox/commit/0b27c37ef61a1a374569cfdf85e05b34574c9c69))
* **verify:** extract transport, policy, and privileged lifecycle ([#401](https://github.com/tuna-os/tacklebox/issues/401)) ([f4de7a4](https://github.com/tuna-os/tacklebox/commit/f4de7a4bb0bec9ceb351dee990bcee7ae000a238))


### Documentation

* add Apache 2.0 LICENSE ([17e8056](https://github.com/tuna-os/tacklebox/commit/17e8056a9fb1325b199d2ce8b38b050997eeaa4a))
* add CONTRIBUTING.md ([a2b49f2](https://github.com/tuna-os/tacklebox/commit/a2b49f2f9c9e45c50b7c42e930e7fd42fbede5c1))
* add GitHub ISO setup guide ([c58ba22](https://github.com/tuna-os/tacklebox/commit/c58ba2262598e3880b12a25f377db37b19beaa6e))
* add license badge to README ([53f69b4](https://github.com/tuna-os/tacklebox/commit/53f69b4b2afb5f01b2bbe094cf022e3899a0ded0))
* add ROADMAP.md ([622e28d](https://github.com/tuna-os/tacklebox/commit/622e28d1974fcdf83965a7cc79d585ad558bf5d4))
* add rollback runbook for a bad tacklebox image publish ([#290](https://github.com/tuna-os/tacklebox/issues/290)) ([5724f46](https://github.com/tuna-os/tacklebox/commit/5724f4645ba0e7d6edff2450cebb759fa47840fb))
* add TODO.md tracking features, bugs, and CI plan ([2ed1f8e](https://github.com/tuna-os/tacklebox/commit/2ed1f8e5f225f584670f8aae0f3324da75d5c58b))
* add tunaos.org cross-link footer ([4e3398c](https://github.com/tuna-os/tacklebox/commit/4e3398c1e3754110cf1693d7a8cfd3f29c35d459))
* add update and status commands; fix code layout in ARCHITECTURE ([b18a4e8](https://github.com/tuna-os/tacklebox/commit/b18a4e80ca33c7115c5414172d344c144e0dea33))
* add working live customization example ([#414](https://github.com/tuna-os/tacklebox/issues/414)) ([55dee40](https://github.com/tuna-os/tacklebox/commit/55dee40681096b0a7e01ac8adff20aec2565055a))
* centralize environment variables reference ([#417](https://github.com/tuna-os/tacklebox/issues/417)) ([c25f9cb](https://github.com/tuna-os/tacklebox/commit/c25f9cb581ac4ab0c07b22c6ba953e80b7c81b47))
* clarify host requirements and GUI multi-platform details in README ([#403](https://github.com/tuna-os/tacklebox/issues/403)) ([7380d54](https://github.com/tuna-os/tacklebox/commit/7380d5460e0ff804b79377408a2aa577114ddab3))
* clear Simplified Technical English findings ([#297](https://github.com/tuna-os/tacklebox/issues/297)) ([c172edf](https://github.com/tuna-os/tacklebox/commit/c172edf4f72622b415cc99e3744ce0e149a02fa7))
* correct the boot-mode enumeration in the user guide ([#275](https://github.com/tuna-os/tacklebox/issues/275)) ([f5d68d1](https://github.com/tuna-os/tacklebox/commit/f5d68d196b27b71bd6829b765a3efe8aef37d52b))
* date the first release gate ([#420](https://github.com/tuna-os/tacklebox/issues/420)) ([d938e78](https://github.com/tuna-os/tacklebox/commit/d938e785811b5b86e52398ca28d025334267956c))
* document automatic initramfs preparation ([75c837b](https://github.com/tuna-os/tacklebox/commit/75c837b39d9dcb360509c49d2e0306621dced904))
* document recipe-gen input format ([#416](https://github.com/tuna-os/tacklebox/issues/416)) ([6ec5cd1](https://github.com/tuna-os/tacklebox/commit/6ec5cd1484ff28494ea5c0f31dd0e7af5a2fa2d0))
* explain day-2 media add and remove operations ([#418](https://github.com/tuna-os/tacklebox/issues/418)) ([84969ca](https://github.com/tuna-os/tacklebox/commit/84969cab3b81098b0244c09e10927f473d6b3718))
* explain Docker and Podman image usage ([#415](https://github.com/tuna-os/tacklebox/issues/415)) ([04fa33a](https://github.com/tuna-os/tacklebox/commit/04fa33a998629008ffb360e1f08250aec85b60b4))
* guide donors to online round-robin Hive setup (#contribute) ([aabbbe9](https://github.com/tuna-os/tacklebox/commit/aabbbe9f00a5404797cd0fe162e760660a1b0164))
* invite compute contributions via the hive contribute page ([#338](https://github.com/tuna-os/tacklebox/issues/338)) ([ee37699](https://github.com/tuna-os/tacklebox/commit/ee376997c13cbefb8ad14ed6ab1fa4281ba33762))
* **ops:** add operational runbooks for builds, ISO generation, and boot troubleshooting ([#262](https://github.com/tuna-os/tacklebox/issues/262)) ([5ba9bf7](https://github.com/tuna-os/tacklebox/commit/5ba9bf7ed312071f3ef13bbdd5681d8ca5a2e234))
* record first-release gate execution status ([#409](https://github.com/tuna-os/tacklebox/issues/409)) ([29a23b1](https://github.com/tuna-os/tacklebox/commit/29a23b1d796dc8a5c03e35e07ef2db0fc199aee2))
* refresh ROADMAP currency post-[#337](https://github.com/tuna-os/tacklebox/issues/337) live squashfs feature ([#406](https://github.com/tuna-os/tacklebox/issues/406)) ([8f1e3c4](https://github.com/tuna-os/tacklebox/commit/8f1e3c4dcde4466680f7426b33f0146318be06bd))
* revise CI plan for two-env smoke on free GHA runners ([163aa3e](https://github.com/tuna-os/tacklebox/commit/163aa3e4d3d73895ddd0da196261247141593d49))
* update ARCHITECTURE.md for Stage 4 CI and provisioning ([c39bf9a](https://github.com/tuna-os/tacklebox/commit/c39bf9aca4a8c0dcc10b9d2692c65c3c2c00ce6f))
* update TODO.md — features shipped vs remaining ([cb45a17](https://github.com/tuna-os/tacklebox/commit/cb45a177c11bd4f9a1853ea4c5cb9ed283282082))
