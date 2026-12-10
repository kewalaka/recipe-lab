# Changelog

## [0.1.1](https://github.com/kewalaka/recipe-lab/compare/recipe-lab-v0.1.0...recipe-lab-v0.1.1) (2026-12-10)


### Features

* add AI extraction, conversion, and red-team eval suite ([#66](https://github.com/kewalaka/recipe-lab/issues/66)) ([94568da](https://github.com/kewalaka/recipe-lab/commit/94568da4d2e907cf613ec37433a2c28e551d5bf9)), closes [#43](https://github.com/kewalaka/recipe-lab/issues/43)
* add Google OIDC auth, edge origin verification, and bearer access ([#33](https://github.com/kewalaka/recipe-lab/issues/33)) ([2b26bf6](https://github.com/kewalaka/recipe-lab/commit/2b26bf695f4151873da61cd73919c85762f08da2))
* add Library browsing, flat tagging, and weighted FTS5 search ([#36](https://github.com/kewalaka/recipe-lab/issues/36)) ([0929de6](https://github.com/kewalaka/recipe-lab/commit/0929de6335c2bdf6a1b1557f14ca4d3c3c178183))
* add production container, Litestream, Azure Bicep & Cloudflare Worker ([#35](https://github.com/kewalaka/recipe-lab/issues/35)) ([d5892e7](https://github.com/kewalaka/recipe-lab/commit/d5892e713f0fa09394fe2b71a9fd258d74fb0af9))
* add public /privacy and /terms pages and Google OAuth app logo ([#63](https://github.com/kewalaka/recipe-lab/issues/63)) ([4e79f18](https://github.com/kewalaka/recipe-lab/commit/4e79f18980111ffe3a57284f149dfa50ae8e12a6))
* add public hero landing page, auth gate, and preview request capture ([#65](https://github.com/kewalaka/recipe-lab/issues/65)) ([85427e4](https://github.com/kewalaka/recipe-lab/commit/85427e44b2c2b72ee6f54ab0fd7cc255cac48b47)), closes [#64](https://github.com/kewalaka/recipe-lab/issues/64)
* add settings, profile, and JSON backup export ([#38](https://github.com/kewalaka/recipe-lab/issues/38)) ([1eac014](https://github.com/kewalaka/recipe-lab/commit/1eac014c03d9fe5080c7c61a75a53caabe7b6fdd))
* **cook:** implement single-view tablet Cook Mode ([#24](https://github.com/kewalaka/recipe-lab/issues/24)) ([#41](https://github.com/kewalaka/recipe-lab/issues/41)) ([ebafc51](https://github.com/kewalaka/recipe-lab/commit/ebafc51362f5d0a64df35e0b83a0712734e22fb2))
* **evals:** add real-world v2 dataset, prompt fixes, and Foundry rubrics ([#73](https://github.com/kewalaka/recipe-lab/issues/73)) ([4a300f7](https://github.com/kewalaka/recipe-lab/commit/4a300f770039f37eab4d22fc0c20991a5a6b12d7))
* **evals:** publish eval runs to Microsoft Foundry project ([#68](https://github.com/kewalaka/recipe-lab/issues/68)) ([6944f23](https://github.com/kewalaka/recipe-lab/commit/6944f23abf3294d55941833d6c6cd5c6885075db))
* **evals:** register Foundry catalog rubrics and add cloud red teaming ([#81](https://github.com/kewalaka/recipe-lab/issues/81)) ([bb8058a](https://github.com/kewalaka/recipe-lab/commit/bb8058ab523cd90c5bb925c406fea1f507151f96))
* **frontend:** add Vince analytics script for recipelab.eat ([#59](https://github.com/kewalaka/recipe-lab/issues/59)) ([d6babb0](https://github.com/kewalaka/recipe-lab/commit/d6babb053ea72a713197b763b5607145900ad1d6))
* implement meal entries and meals & ideas home ([#23](https://github.com/kewalaka/recipe-lab/issues/23)) ([#39](https://github.com/kewalaka/recipe-lab/issues/39)) ([b4a9d08](https://github.com/kewalaka/recipe-lab/commit/b4a9d086dcc2b15ae4f981291ab5b85f13439347))
* **importer:** Quick Import Part 2 outcomes, hero photo & unified + New Recipe flow ([#44](https://github.com/kewalaka/recipe-lab/issues/44)) ([851f783](https://github.com/kewalaka/recipe-lab/commit/851f783dfad6a66016e1ffcc2068746b776be37f))
* **import:** implement Quick Import Part 1 URL/text extraction and review studio ([#40](https://github.com/kewalaka/recipe-lab/issues/40)) ([301b649](https://github.com/kewalaka/recipe-lab/commit/301b649dfce89ab5eaa482755498f1001906bc69))
* **infra:** add 8 summarized Cloudflare IPv4 ingress rules on ACA Express ([#79](https://github.com/kewalaka/recipe-lab/issues/79)) ([f1de810](https://github.com/kewalaka/recipe-lab/commit/f1de810bd1a957830f1ec6335e81744e863ece8c))
* **infra:** add Microsoft Foundry project and App Insights connection ([#67](https://github.com/kewalaka/recipe-lab/issues/67)) ([b1b4cf0](https://github.com/kewalaka/recipe-lab/commit/b1b4cf073ec3bd61eb915ddc80ab0f106bc0f164))
* **infra:** enable App Insights managed OTLP for AI Gateway monitoring & rename aliases ([#58](https://github.com/kewalaka/recipe-lab/issues/58)) ([6d3455c](https://github.com/kewalaka/recipe-lab/commit/6d3455c02b5787515310eea0f59cf88ac2bde239))
* **infra:** migrate Bicep to AVM, add .bicepparam, and deploy via Deployment Stacks ([#49](https://github.com/kewalaka/recipe-lab/issues/49)) ([6a7061b](https://github.com/kewalaka/recipe-lab/commit/6a7061bb375c0dc473ce98e8dde76249e87f2fcc))
* **infra:** move Microsoft Foundry project to swedencentral ([#72](https://github.com/kewalaka/recipe-lab/issues/72)) ([2034514](https://github.com/kewalaka/recipe-lab/commit/20345144c20c537141c04360e2c94644bf0a79da))
* **lab:** add experiments, variants, side-by-side diffs, and history ([#42](https://github.com/kewalaka/recipe-lab/issues/42)) ([3d556d5](https://github.com/kewalaka/recipe-lab/commit/3d556d5fcc6e9b9fe7cc735b23de45fcd2781231))
* **observability:** add Go OpenTelemetry (GenAI spans + OTLP) and seed prepare eval trace capture ([#56](https://github.com/kewalaka/recipe-lab/issues/56)) ([49659d8](https://github.com/kewalaka/recipe-lab/commit/49659d805e4f8b1a760047c1f6cb8259d4e8534e))
* polish Library cards, pagination, and Kitchen Experiments naming ([#69](https://github.com/kewalaka/recipe-lab/issues/69)) ([68ee704](https://github.com/kewalaka/recipe-lab/commit/68ee7046801bfb85d85edc1b3af042f8beaef128))
* recipe detail actions and optional JPEG hero photos ([#34](https://github.com/kewalaka/recipe-lab/issues/34)) ([b39493e](https://github.com/kewalaka/recipe-lab/commit/b39493ec180dd8203f8ad3469a3287cab8a27833))
* reset repo, add v1 SQLite schema, Countertop Dock shell, Recipe API & CI ([29db0f6](https://github.com/kewalaka/recipe-lab/commit/29db0f63091afa3523f954e2089d1b35707eb885)), closes [#18](https://github.com/kewalaka/recipe-lab/issues/18)
* **seed:** add disposable seed prepare and idempotent load CLI ([#48](https://github.com/kewalaka/recipe-lab/issues/48)) ([547f47f](https://github.com/kewalaka/recipe-lab/commit/547f47f86916bd6553cf3358345715774c05136c))


### Bug Fixes

* **infra:** fix AI Gateway policy scope and OTLP DCR dataSources validation ([#54](https://github.com/kewalaka/recipe-lab/issues/54)) ([fb4c8dd](https://github.com/kewalaka/recipe-lab/commit/fb4c8dd4cc8e6c4089f78762ea441955110c301e))
* **infra:** remove unsupported period='day' requestRateLimit on AI Gateway models ([#55](https://github.com/kewalaka/recipe-lab/issues/55)) ([f5ce055](https://github.com/kewalaka/recipe-lab/commit/f5ce0553c2ce8d133e3877749aab3d1b7698a19b))
* **infra:** set modelCapacity = 250 in main.bicepparam ([#62](https://github.com/kewalaka/recipe-lab/issues/62)) ([7f7c014](https://github.com/kewalaka/recipe-lab/commit/7f7c0146fa14234e44538813aa3991dd27724f10))
* remove unsupported terminationGracePeriodSeconds from ACA Express Bicep ([#37](https://github.com/kewalaka/recipe-lab/issues/37)) ([8e85662](https://github.com/kewalaka/recipe-lab/commit/8e8566200aa6fd27dd9ed0ca57fac4346c77e751))


### Performance Improvements

* **aca:** instrument Litestream restore and add fast healthz probes ([#83](https://github.com/kewalaka/recipe-lab/issues/83)) ([9148b5f](https://github.com/kewalaka/recipe-lab/commit/9148b5f91b2e546a12b6e282bf6440869a294f03))
