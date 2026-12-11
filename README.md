# CPA-Usage-Keeper-ex

<img align="right" src="./ex-badge.svg" alt="EX fork" width="76" />

基于 [cpa-usage-keeper](https://github.com/Willxup/cpa-usage-keeper) 的用量与成本分析服务。相同模型通过不同凭证调用时，可以分别定价。点开一笔请求的费用，就能对照配置价与官方参考价，查清差额来自哪个费率。

[上游使用说明（中文）](README.zh.md) · [旧库费用升级说明](docs/stored-pricing-upgrade.md) · [功能与测试索引](docs/fork/REQUIREMENTS.md)

## 使用本库的改进

### 为同一模型设置两种价格

假设凭证 A 使用官方价格，凭证 B 有单独的协议价。只需修改 B 对应的单元格。

1. 管理员打开「价格矩阵」，点击「同步凭证」，按别名或供应商找到 B，再搜索模型。界面只显示密钥掩码，短密钥不显示片段。
2. 选择 B 与该模型交叉的单元格，点击「编辑价格」。选择计价方式，填写普通输入、输出、缓存读取、缓存写入四项费率，单位为美元／百万 Token。明确免费的项目填 `0`，不要用零代替未知价格。
3. 保存后，在请求列表点开 B 的费用，核对「配置价估算费用」「基准参考费用」及各项明细。要撤销协议价，选择「清除并继承官方价格」。

同一组价格可通过「设置所选价格」批量应用，每批最多 5,000 个单元格。若保存失败，整批都不会生效。刷新官方价格时，先预览来源和变更，再确认应用。刷新失败会保留上次的价格。

## 相对上游的主要改进

### 调价后，昨天的费用会变吗？

| 你想回答的问题 | 查看位置 | 调价后的结果 |
| --- | --- | --- |
| 昨天的流量按今天的价格要花多少？ | 当前费用的概览、对比和请求明细 | 按当前规则重新估算。若提示计价快照不一致，点「刷新全部费用」再比较。 |
| 当时记录了多少费用？ | 已存费用的概览、对比、事件和导出，接口位于 `/api/v1/usage/stored/` 下 | 读取已保存的金额。普通调价和查询不会改写历史记录，缺失金额也不会算成免费。 |

请求列表只显示配置价估算。展开费用详情可核对价格来源、命中模型和计价快照 ID。**「部分可用」只包含已知项目的小计**，例如缓存写入费率缺失时，应先补齐价格再比较总额。

普通启动不会自动回填旧库费用。如需迁移，请先阅读[备份与升级条件](docs/stored-pricing-upgrade.md)，并以 `/api/v1/startup/status` 返回 `phase=ready` 作为就绪依据。

### 让成员只读查看本地排行

管理员可以维护本地 API Key 的排行资料，并管理社区排行参与状态。API Key Viewer 默认看不到本地榜。要开放本地榜，先确认服务已启用登录保护（`AUTH_ENABLED=true`），再设置 `API_KEY_VIEWER_LOCAL_RANKING_ENABLED=true` 并重启服务。查看者登录后，打开「排行榜」→「本地」。

查看者只能读榜。权限撤销或会话过期后，页面会清掉本地排行数据。重新授权时必须确认是同一个查看者，延迟返回的旧请求不能恢复显示。

### 区分本地错误和上游拒绝

管理员可通过 `GET /api/v1/usage/identities/:id/errors` 查看指定身份的错误事件。`code` 是本地分类，`upstream_code` 仅在上游提供受支持的结构化错误码时出现。例如 `context_length_exceeded` 可帮助定位上下文过长。API Key Viewer 无权读取这组凭证错误详情。

<details>
<summary>功能记录与相关议题</summary>

- 上游错误码 · [CPA #111](https://github.com/williamxhero/CPA/issues/111)
- 分层定价体系 · [#1](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/1)、[#3](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/3)、[#5](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/5)、[#6](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/6)、[#14](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/14)、[#17](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/17)、[#33](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/33)
- 渠道与成员价格 · [#4](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/4)、[#7](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/7)、[#16](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/16)
- 官方目录与凭证价格矩阵 · [#18](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/18)、[#19](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/19)、[#20](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/20)、[#21](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/21)
- 双成本估算与可解释差异 · [#8](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/8)
- 主体同步与隐私标签 · [#2](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/2)、[#9](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/9)、[#15](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/15)、[#31](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/31)
- 持久化分析与实时视图 · [#13](https://github.com/williamxhero/CPA-Usage-Keeper-ex/issues/13)

</details>
