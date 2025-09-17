# midas-price-alerts

面向 Midas.app 社区的以太坊预言机价格监控与告警项目，由志愿者免费维护。

## 项目现状

🚧 **筹备阶段**：我们正在梳理需求、规划架构，并着手实现首批 Go 服务，代码结构会频繁调整，欢迎一起讨论方向。

## 项目愿景

- 链上直接获取并记录预言机价格更新，提供透明、可追溯的数据源。
- 及时识别喂价延迟、异常波动或可疑行为，降低 DeFi 用户风险。
- 作为 Midas.app 社区的开源基础设施，让更多项目能够复用监控能力。

## 核心模块（规划中）

- **Watcher**：监听以太坊上的聚合器合约，捕获并补充预言机更新事件。
- **Evaluator**：根据可配置规则（如价差阈值、心跳检查）判断是否触发告警。
- **Alert Router**：把告警推送到 Discord、Telegram、邮件等社区渠道，并附带上下文信息。
- **Storage / API**：储存历史观测数据，为看板、分析与审计提供接口。

> 首个版本将优先支持 Chainlink 这一类聚合器，后续会视社区需求扩展到更多预言机与公链。

## 快速开始

当前仓库仅包含基础脚手架，随着功能落地会补充更多命令与配置示例。

前期贡献建议：

1. 安装 [Go 1.24](https://go.dev/doc/install) 或更高版本。
2. Fork 或克隆仓库。
3. 通过 Issue 或讨论区同步需求，避免重复劳动。
4. 欢迎在 `cmd/` 或 `internal/` 目录内提出模块化结构方案。

可参考仓库中的 `config.example.toml`，结合各预言机参数和 RPC 限额调整配置后再启动服务。

### 原生部署（服务器）

1. 在仓库根目录执行 `./scripts/install_native.sh`，脚本会复制 `config.example.toml`、收集 Telegram 凭据并编译可执行文件到 `bin/`。
2. 检查并根据需要编辑 `config/config.toml`（尤其是 RPC endpoint 和监控资产列表）。
3. 前台运行：`./scripts/run.sh`；需要后台常驻可结合 `screen/tmux` 或下述 systemd 模板。
4. 如需开机自启，可参考 `deploy/systemd/midas-price-alerts.service`，将仓库同步到 `/opt/midas-price-alerts` 后，复制该文件到 `/etc/systemd/system/` 并执行 `sudo systemctl enable --now midas-price-alerts`。

## 路线图想法

- ✅ 明确 v0 版本的 Watcher 功能范围。
- 🔄 实现链上事件监听与价格标准化流程。
- 🔄 构建基础告警规则引擎（从价差阈值开始）。
- 🔄 接入 Discord Webhook 与 Telegram Bot 告警通知。
- 🔄 提供链上事件与告警的可视化看板或指标。
- 🔄 搭建回归测试与模拟环境，避免噪声告警。

若有急需的功能或改进点，欢迎直接提出 Issue 或提交 PR。

## 贡献方式

1. 先发起 Issue 描述问题或新功能，并补充期望效果。
2. 与维护者或社区讨论设计方案（Discord / GitHub Discussions 规划中）。
3. 提交关联 Issue 的 PR，建议附带必要测试或说明。
4. 大家都是志愿者，友善协作、及时反馈尤为重要。

如需提前同步想法，也可以发起草稿 PR 或设计文档。

## 社区与支持

- GitHub Issues：问题反馈、功能请求、使用疑问。
- GitHub Discussions（待开启）：架构讨论、研究资料、社区动态。
- 实时聊天渠道：Midas.app 公共建设者频道将择期公布。

## 许可证

本项目采用 MIT 开源许可证，详情见 `LICENSE` 文件。

## 致谢

感谢 Midas.app 社区持续分享预言机安全事件、沉淀最佳实践，让 DeFi 生态更安全。若想加入核心维护或提出建议，欢迎直接创建 Issue 与我们联系。
