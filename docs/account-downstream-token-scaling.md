# 账号下游 Token 阈值倍率

在账号的新建或编辑页面配置「下游 Token 阈值倍率」，用于在单次请求输入或输出 token 超过设定阈值时，同步放大返回给下游的 `usage`、本站用户使用记录及客户扣费，而账号真实成本/利润统计与账号配额保持按原始用量计算。默认关闭，现有账号保持原有行为。

## 规则

- 按单次请求判断，输入和输出各有独立阈值、独立倍率；不是账号累计用量。
- 只有该项 token **严格大于**阈值时才生效；等于阈值不生效。
- 生效后对该项完整计数乘倍率，不是仅对超出阈值的部分乘倍率。
- 结果向上取整。例如阈值为 10、倍率为 1.5 时，11 token 返回 17；10 token 仍返回 10。
- 阈值允许 0～1,000,000,000,000 的整数，倍率允许 1～100 的小数。倍率 1 不改变计数。
- 普通 JSON、SSE 流式响应与 OpenAI Responses WebSocket 转发采用相同的计数规则。SSE 中每个 usage 事件按该事件报告的累计值计算，不对已返回的值反复乘倍。

例如输入阈值 100,000、输入倍率 1.5，输出阈值 10,000、输出倍率 2：一次请求输入 120,000、输出 8,000，返回输入 180,000、输出 8,000。若原始总数为 128,000，返回总数为 188,000。

## 用量与计费口径

此配置同步作用于三处，保证客户侧口径一致：
1. **返回下游的响应 `usage`**（JSON / SSE / OpenAI Responses WebSocket）；
2. **本站使用记录**（`usage_logs` 的 `input_tokens`、`output_tokens`、`total_cost`、`actual_cost`）；
3. **客户计费消耗**（余额扣费、订阅额度消耗、API Key 限额与用户平台配额）。

**账号真实成本统计、利润统计与账号自身配额（`account_stats_cost` / `account_cost` / 账号日周总额度）不受放大影响**，继续按上游实际原始用量计算。

缓存、推理等明细不乘倍。支持的主计数字段如下：

| 协议 | 输入字段 | 输出字段 | 总数字段 |
| --- | --- | --- | --- |
| OpenAI Chat Completions | `prompt_tokens` | `completion_tokens` | `total_tokens` |
| OpenAI Responses | `input_tokens` | `output_tokens` | `total_tokens` |
| Anthropic Messages | `input_tokens` | `output_tokens` | 如存在则调整 `total_tokens` |
| Gemini | `promptTokenCount` | `candidatesTokenCount` | `totalTokenCount` |

总数按输入、输出增加量同步增加，保留 Gemini 思考 token 等其他组成部分。不存在的计数字段不会被补造；无效、负数、非整数计数保持原样。极端大值封顶于 JavaScript 安全整数上限 9,007,199,254,740,991。

Anthropic 的原生 `input_tokens` 不包含缓存读写，因此默认输入阈值也不包含缓存。若另行开启「禁用缓存计费」，先沿用该功能将缓存合并为普通输入，再判断下游倍率阈值。OpenAI 和 Gemini 的主输入计数本身包含缓存；缓存明细保持原值，增加部分体现为普通输入用量。

不修改模型文本、工具调用参数、HTTP 非 2xx 响应或没有 usage 的响应；不凭空增加未返回的 usage。压缩且未解码的 HTTP 响应、WebSocket 不透明二进制帧保持原样；WebSocket 用量改写针对 Responses JSON 文本帧。此功能不改变模型上下文限制，也不影响 token 预估接口。

## 管理 API

配置保存在账号 `extra.downstream_token_scaling`，无需数据库结构迁移：

```json
{
  "extra": {
    "downstream_token_scaling": {
      "enabled": true,
      "input_threshold": 100000,
      "input_multiplier": 1.5,
      "output_threshold": 10000,
      "output_multiplier": 2
    }
  }
}
```

新建、编辑和批量更新均校验类型与范围，非法配置返回 `INVALID_DOWNSTREAM_TOKEN_SCALING`。编辑时省略此键保留已有配置；设为 `null` 清除配置；设 `enabled: false` 可关闭并保留数值。对象中未提供的字段采用默认值（关闭、阈值 0、倍率 1），不对旧对象逐字段合并。向已有全量 `extra` 更新接口提交时，仍需遵守该接口对其他 extra 字段的保留要求。

运行时遇到非法旧配置自动视为关闭，避免异常数据影响请求转发。无需配置的账号不增加响应缓冲。每次 HTTP 转发尝试或 WebSocket 会话开始时快照配置；修改后，新请求使用新配置，已有 WebSocket 长连接需重新连接才能采用新配置。
