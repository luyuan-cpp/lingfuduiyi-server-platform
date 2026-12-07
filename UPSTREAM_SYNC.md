# 上游 `luyuan-cpp/xuanming-server-mmo` Bug 修复同步说明

本仓库 (`luyuan-cpp/lingfuduiyi-server-platform`) 以 [`luyuan-cpp/xuanming-server-mmo`](https://github.com/luyuan-cpp/xuanming-server-mmo) `main` 分支提交 `921f7e89ce37e5382bf6974b1b87fd76a054f088` 为干净单提交基线建立（零历史包袱），并保留 `upstream` 上游远端同步链路。

## 零侵入隔离纪律

1. **零修改上游原有文件**：《灵符对弈》全部新增局外业务（多端登录、版本化云存档、121 卡牌收藏与 30 张牌组校验/合成、1–5 人弹性开黑房与不可拆整队补位匹配、良心 0 数值商业化校验与按端分层商城、多卷永不过期游历通行证、4 周滚存灵玉蓄水池、全队春节招财视觉共鸣、永久免广告卡自动跳过及独立战斗服 HMAC 票据/签名结算回调）均严格隔离在 `go/lf_lobby/` 目录内。
2. **绝不依赖上游战斗服**：《灵符对弈》是 1–5 人弹性多人联机卡牌对弈与秘境共斗游戏，实时战斗权威逻辑由主控仓独立子模块 `server-battle/`（`luyuan-cpp/lingfuduiyi-server-battle`）承担，平台服仅通过轻量 HTTP + HMAC-SHA256 签名票据/回调解耦对接。
3. **低冲突跟进上游 Bug 修复**：上游修复框架、网络或并发严重 Bug 时，通过以下脚本精准拉取并 cherry-pick，几乎零冲突。

## 同步上游 Bug 修复命令

```powershell
# 查看上游自基线以来的新提交
pwsh ./go/lf_lobby/scripts/sync_upstream_bugfix.ps1 -ListOnly

# 精准合入上游单个 Bug 修复提交
pwsh ./go/lf_lobby/scripts/sync_upstream_bugfix.ps1 -Commit <upstream_sha>
```

同步完成后请同步更新根目录 `.upstream-base-sha`。
