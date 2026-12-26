# YMBI Go HTTP 接口手册

对应 `github.com/krisdiano/ymbi-go` 当前实现。示例来自 2026-12-19 的临时 DuckDB 实测，密码和令牌已替换。示例数据展示一个商品组从导入销售数据、设定目标到查询达成率的过程。删除和退出操作在测试结束时执行。

## 通用约定

- 默认服务地址 `http://127.0.0.1:8001`。经 Nginx 使用站点的同一路径。URL 末尾不要额外添加斜杠。
- 除登录和 SQL 外，所有接口携带登录后得到的 `bi_session` Cookie。表中的「登录」包括普通账号和 super。
- 除 SQL 外，所有 POST（包括登录）均须发送 `X-BI-Request: 1`。传入非空 `Origin` 时须与配置的允许来源完全匹配。
- JSON 请求使用 `Content-Type: application/json`。未知字段会被拒绝。两个文件接口使用 `multipart/form-data`，每次只上传一个 .csv 文件，支持 UTF-8、带 BOM 的 UTF-8 和 GB18030。默认文件上限 100 MiB，整个请求额外预留 128 KiB。
- 成功默认 HTTP 200，响应直接返回 JSON。删除商品组成功返回 204 空响应。错误格式见文末。
- 日用 `YYYY-MM-DD`，月用 `YYYY-MM`。经营分析的 `product_ids` 和月度趋势的 `group_ids` 可省略或传 `[]` 选全部，默认最多 1000 个字符串。筛选数组不接受 null 或空白元素。商品 ID 请保留前导零。商品和渠道候选缓存默认每隔 5 分钟按需刷新。
- 数量、金额和百分比指标按字符串返回，部分无值字段为 null。金额和百分比保留两位小数，百分比不含 %，例如 `"25.00"` 表示 25%。记录数、天数为 JSON 整数。

| 指标键 | 含义 | 单位 |
|---|---|---|
| net_valid_quantity | 净有效量 | 件 |
| net_valid_amount | 净有效金额 | 元 |
| net_delivered_quantity | 净妥投量 | 件 |
| net_delivered_amount | 净妥投金额 | 元 |

## 接口目录

| 序号 | 用途 | 方法和路径 | 权限 |
|---|---|---|---|
| 1 | [登录](#api-1) | `POST /api/auth/login` | 公开 |
| 2 | [检查登录状态](#api-2) | `GET /api/auth/session` | 登录 |
| 3 | [退出登录](#api-3) | `POST /api/auth/logout` | 登录 |
| 4 | [导入销售数据](#api-4) | `POST /api/import` | super |
| 5 | [数据概览](#api-5) | `GET /api/overview` | 登录 |
| 6 | [商品和渠道候选项](#api-6) | `GET /api/dimensions` | 登录 |
| 7 | [经营数据分析](#api-7) | `POST /api/analysis/query` | 登录 |
| 8 | [日度与月度趋势](#api-8) | `POST /api/trends/query` | 登录 |
| 9 | [商品组列表](#api-9) | `GET /api/product-groups` | 登录 |
| 10 | [新增或更新商品组](#api-10) | `POST /api/product-groups` | super |
| 11 | [删除商品组](#api-11) | `POST /api/product-groups/{id}/delete` | super |
| 12 | [查询目标](#api-12) | `GET /api/targets` | 登录 |
| 13 | [保存目标](#api-13) | `POST /api/targets` | super |
| 14 | [导入目标](#api-14) | `POST /api/targets/import` | super |
| 15 | [达成预览](#api-15) | `POST /api/targets/preview` | 登录 |
| 16 | [只读 SQL 查询](#api-16) | `POST /api/sql/query` | 独立 token |
| 17 | [账号列表](#api-17) | `GET /api/accounts` | 登录 |
| 18 | [新增账号](#api-18) | `POST /api/accounts` | super |
| 19 | [重置密码](#api-19) | `POST /api/accounts/reset-password` | super |
| 20 | [删除账号](#api-20) | `POST /api/accounts/delete` | super |
| 21 | [调整商品组顺序](#api-21) | `POST /api/product-groups/reorder` | super |
| 22 | [清理失效月度目标](#api-22) | `POST /api/targets/cleanup` | super |

<a id="api-1"></a>

## 1. 登录

`POST /api/auth/login` · 公开

### 请求

```json
{
  "username": "super",
  "password": "示例密码"
}
```

请求体上限 4 KiB。成功通过 `Set-Cookie` 写入 `bi_session`，请由客户端保存。`expires_at` 是 Unix 秒，`can_write` 表示是否具有业务写权限。默认会话有效 72 小时。同一 IP 在 1 分钟内累计失败 5 次后，后续尝试在窗口内返回 429。

### 成功响应

```json
{
  "username": "super",
  "expires_at": 1797914561,
  "role": "super",
  "can_read": true,
  "can_write": true,
  "can_export": true
}
```

<a id="api-2"></a>

## 2. 检查登录状态

`GET /api/auth/session` · 登录

### 请求

无需请求体。

无有效会话时返回 401。所有字段与登录一致。viewer 仅可查看，operator 还可以导出，super 可以执行全部业务操作。

### 成功响应

```json
{
  "username": "super",
  "expires_at": 1797914561,
  "role": "super",
  "can_read": true,
  "can_write": true,
  "can_export": true
}
```

<a id="api-3"></a>

## 3. 退出登录

`POST /api/auth/logout` · 登录

### 请求

无需请求体。

注销当前会话并清除 Cookie。可发送空对象 `{}`。

### 成功响应

```json
{
  "ok": true
}
```

<a id="api-4"></a>

## 4. 导入销售数据

`POST /api/import` · super

### 请求

使用 `multipart/form-data` 提交三个字段。

| 字段 | 类型 | 含义 |
|---|---|---|
| file | 文件 | 一个带表头的 .csv 文件 |
| mode | 字符串 | `append` 新增，`overwrite` 覆盖 |
| mapping | JSON 字符串 | 键是接口字段，值是 CSV 原表头。示例见下方 |

```json
{
  "biz_date": "年月日",
  "channel_level1": "一级渠道",
  "channel_level2": "二级渠道",
  "channel_level3": "三级渠道",
  "category_level1": "一级品类",
  "category_level2": "二级品类",
  "category_level3": "三级品类",
  "product_id": "商品ID",
  "product_name": "商品名称",
  "net_valid_quantity": "净有效量",
  "net_valid_amount": "净有效金额",
  "net_delivered_quantity": "净妥投量",
  "net_delivered_amount": "净妥投金额"
}
```

示例文件

```csv
年月日,一级渠道,二级渠道,三级渠道,一级品类,二级品类,三级品类,商品ID,商品名称,净有效量,净有效金额,净妥投量,净妥投金额
2026/12/1,线下,米家,自营,生态链,数码家装,健身小件,60444,米家智能哑铃,3,300,3,258.70
2026/12/3,线下,米家,自营,生态链,数码家装,健身小件,60444,米家智能哑铃,2,200,3,258.70
```

必填映射为 `biz_date`、`product_id` 和四项指标。其余列可省略或映射为空字符串。表头非空且唯一，每列只能映射一次。日期支持 `2026/9/8`、`2026-9-8` 及补零形式。数量为有符号 64 位整数，金额精度为 DECIMAL(18,2)。

同一商品 ID 在文件内及与库中已有数据之间必须同名，区分大小写，校验在覆盖删除前进行。名称缺失也参与校验。日期、渠道和商品相同的多行逐行保留。新增遇到任意已存在日期返回 409。覆盖只替换文件列出的日期，当天未上传的商品及渠道原记录也会被删除。整个批次在一个事务中执行。

`imported_days` 为本次不同日期数，`imported_records` 为写入行数，`replaced_days` 和 `deleted_records` 为替换的已有日期数及删除行数。`missing_dates` 仅列出本次文件最早至最晚日期之间的缺失日期，空数组表示无空洞。`completed_at` 为 UTC 时间。

### 成功响应

```json
{
  "completed_at": "2026-12-19T04:42:41.929176Z",
  "deleted_records": 0,
  "imported_days": 2,
  "imported_records": 2,
  "missing_dates": [
    "2026-12-02"
  ],
  "mode": "append",
  "replaced_days": 0
}
```

<a id="api-5"></a>

## 5. 数据概览

`GET /api/overview` · 登录

### 请求

无需请求体。

返回全库行数、起止日期和其间的空洞。当天任意一条销售记录都算有数据。空库时两端日期均为 `null`，缺失日期列表为 `[]`。

### 成功响应

```json
{
  "earliest_date": "2026-12-01",
  "latest_date": "2026-12-03",
  "missing_date_count": 1,
  "missing_dates": [
    "2026-12-02"
  ],
  "total_records": 2
}
```

<a id="api-6"></a>

## 6. 商品和渠道候选项

`GET /api/dimensions` · 登录

### 请求

无需请求体。

经营分析和商品组管理共用。`products[]` 为 `{id,name}`，`channels[]` 为 `{level1,level2}`，缺失的渠道层级用 `null` 表示。按完整渠道路径去重。候选项来自维度缓存，销售统计直接读取实际数据。

### 成功响应

```json
{
  "channels": [
    {
      "level1": "线下",
      "level2": "米家"
    }
  ],
  "products": [
    {
      "id": "60444",
      "name": "米家智能哑铃"
    }
  ]
}
```

<a id="api-7"></a>

## 7. 经营数据分析

`POST /api/analysis/query` · 登录

### 请求

```json
{
  "start_date": "2026-12-01",
  "end_date": "2026-12-03",
  "scope": "default",
  "product_ids": [
    "60444"
  ]
}
```

起止日期必填，含首尾，默认最多 3661 天。请求体上限 64 KiB。可选 `scope` 为 `default`（默认全部）、`so`（排除京东）、`si`（排除京东（SO））。

可选字段 `previous`（环比）和 `year_ago`（同比）可分别指定。每个字段都需要完整的起止日期，包含首尾，各段独立受 `max_analysis_days` 限制，默认 3661 天。允许和本期天数不同，直接比较区间合计。省略任一字段，该项自动跟随本期。

下面的请求只自定义环比，同比仍取去年同期。

```json
{
  "start_date": "2026-12-01",
  "end_date": "2026-12-03",
  "previous": { "start_date": "2026-11-24", "end_date": "2026-11-26" }
}
```

- `comparison_rule` 描述环比规则。`calendar_month` 向前取等数量的完整自然月，`equal_days` 向前取相同天数，`custom` 使用显式传入的环比范围。默认同比取去年同期，整月对齐月末。
- `periods` 包含 `current`、`previous`、`year_ago`。各自的 `expected_days`、`covered_days`、`records` 分别为日历天数、有记录天数、行数。
- `summary` 是总体指标。各渠道位于 `channels[]`，按 `channel.level1` 和 `channel.level2` 组合分组。`channels[].products[]` 中的 `product` 对象提供商品 ID 和名称。渠道与商品的 `metrics` 和顶层 `summary` 共用指标结构。
- 每项指标中 `previous_change_pct` 为环比，`year_change_pct` 为同比，按（当前值 − 基期值）÷ 基期绝对值 × 100 计算。无记录时相应值为 `null`。基期为零或任一期缺失时增长率为 `null`。

### 成功响应

```json
{
  "channels": [
    {
      "channel": {
        "level1": "线下",
        "level2": "米家"
      },
      "metrics": {
        "net_delivered_amount": {
          "current": "517.40",
          "previous": null,
          "year_ago": null,
          "previous_change_pct": null,
          "year_change_pct": null
        },
        "net_delivered_quantity": {
          "current": "6",
          "previous": null,
          "year_ago": null,
          "previous_change_pct": null,
          "year_change_pct": null
        },
        "net_valid_amount": {
          "current": "500.00",
          "previous": null,
          "year_ago": null,
          "previous_change_pct": null,
          "year_change_pct": null
        },
        "net_valid_quantity": {
          "current": "5",
          "previous": null,
          "year_ago": null,
          "previous_change_pct": null,
          "year_change_pct": null
        }
      },
      "products": [
        {
          "metrics": {
            "net_delivered_amount": {
              "current": "517.40",
              "previous": null,
              "year_ago": null,
              "previous_change_pct": null,
              "year_change_pct": null
            },
            "net_delivered_quantity": {
              "current": "6",
              "previous": null,
              "year_ago": null,
              "previous_change_pct": null,
              "year_change_pct": null
            },
            "net_valid_amount": {
              "current": "500.00",
              "previous": null,
              "year_ago": null,
              "previous_change_pct": null,
              "year_change_pct": null
            },
            "net_valid_quantity": {
              "current": "5",
              "previous": null,
              "year_ago": null,
              "previous_change_pct": null,
              "year_change_pct": null
            }
          },
          "product": {
            "id": "60444",
            "name": "米家智能哑铃"
          }
        }
      ]
    }
  ],
  "comparison_rule": "equal_days",
  "periods": {
    "current": {
      "covered_days": 2,
      "end_date": "2026-12-03",
      "expected_days": 3,
      "records": 2,
      "start_date": "2026-12-01"
    },
    "previous": {
      "covered_days": 0,
      "end_date": "2026-11-30",
      "expected_days": 3,
      "records": 0,
      "start_date": "2026-11-28"
    },
    "year_ago": {
      "covered_days": 0,
      "end_date": "2025-12-03",
      "expected_days": 3,
      "records": 0,
      "start_date": "2025-12-01"
    }
  },
  "summary": {
    "net_delivered_amount": {
      "current": "517.40",
      "previous": null,
      "year_ago": null,
      "previous_change_pct": null,
      "year_change_pct": null
    },
    "net_delivered_quantity": {
      "current": "6",
      "previous": null,
      "year_ago": null,
      "previous_change_pct": null,
      "year_change_pct": null
    },
    "net_valid_amount": {
      "current": "500.00",
      "previous": null,
      "year_ago": null,
      "previous_change_pct": null,
      "year_change_pct": null
    },
    "net_valid_quantity": {
      "current": "5",
      "previous": null,
      "year_ago": null,
      "previous_change_pct": null,
      "year_change_pct": null
    }
  }
}
```

<a id="api-8"></a>

## 8. 日度与月度趋势

`POST /api/trends/query` · 登录

### 日度趋势

```json
{
  "granularity": "day",
  "start_date": "2026-11-01",
  "end_date": "2026-11-30",
  "group_ids": ["d829f3a97b83102f3c2ec1257ef8264b"]
}
```

`day` 必须选择至少一个有效商品组。按当前组成员的商品 ID 去重，统计全部真实二级渠道。查询和环比时段均含首尾，各自遵守 `max_analysis_days`。环比默认紧邻查询起点向前取相同天数，包括选择完整月份时。可传 `"previous":{"start_date":"2026-10-01","end_date":"2026-10-31"}` 指定其他时段。不可混用日、月参数。

- `previous` 返回实际使用的环比起止日期。
- `items[]` 按日升序，含 `date`、`records`、`metrics` 和 `channels`。后两项结构与月度趋势相同。以两段时间内渠道的并集为准，缺失日期和渠道补零。
- `summary[]` 第一行为合计（`type=total`），之后依次与每天的 `channels` 对应，真实二级渠道在前，SO、SI 在后。每行包含 `name`、`type`、`metrics`（本期累计）、`previous`（上期累计）和 `growth`（环比）。四个指标的环比均以百分数字符串返回，上期为零时返回 `null`。SO、SI 不重复计入合计。

### 月度趋势请求

省略 `granularity` 或传 `"month"` 使用月度趋势。

```json
{
  "start_month": "2026-12",
  "end_month": "2026-12",
  "group_ids": []
}
```

起止月份必填，包含首尾，默认最多 120 个月。请求体上限 64 KiB。按 `GET /api/product-groups` 列表选择商品组，省略 `group_ids` 或传 `[]` 时使用全部当前商品组。成员按商品 ID 取并集，未归组商品不参与。不存在的组 ID、旧参数 `product_ids` 和 `channels` 均返回 400。

`items` 按月升序。每月的 `metrics` 和 `records` 仅统计真实渠道。`channels` 按二级渠道名称合并，不区分一级渠道。缺名归入“未填写二级渠道”。各月的渠道顺序相同，范围内出现过的渠道在没有记录的月份补零。`status` 为 `completed`、`current` 或 `future`。

`type=channel` 表示真实二级渠道。`type=so` 排除“京东”，`type=si` 排除“京东（SO）”。这两行不参与合计或占比。没有匹配商品时，各月合计和虚拟渠道均返回零。响应不含商品组或商品明细。

### 成功响应

```json
{
  "items": [
    {
      "month": "2026-12",
      "records": 2,
      "status": "current",
      "metrics": {"net_valid_quantity":"5","net_valid_amount":"500.00","net_delivered_quantity":"6","net_delivered_amount":"517.40"},
      "channels": [
        {"name":"京东","type":"channel","records":2,"metrics":{"net_valid_quantity":"5","net_valid_amount":"500.00","net_delivered_quantity":"6","net_delivered_amount":"517.40"}},
        {"name":"SO","type":"so","records":0,"metrics":{"net_valid_quantity":"0","net_valid_amount":"0.00","net_delivered_quantity":"0","net_delivered_amount":"0.00"}},
        {"name":"SI","type":"si","records":2,"metrics":{"net_valid_quantity":"5","net_valid_amount":"500.00","net_delivered_quantity":"6","net_delivered_amount":"517.40"}}
      ]
    }
  ]
}
```

<a id="api-9"></a>

## 9. 商品组列表

`GET /api/product-groups` · 登录

### 请求

无需请求体。

`items[]` 按已保存顺序返回，不含优先级数值。组和成员均使用 `id`、`name`。可选商品单独从 `/api/dimensions` 获取。

### 成功响应

```json
{
  "items": [
    {
      "id": "d829f3a97b83102f3c2ec1257ef8264b",
      "name": "智能哑铃",
      "members": [
        {
          "id": "60444",
          "name": "米家智能哑铃"
        }
      ]
    }
  ]
}
```

<a id="api-10"></a>

## 10. 新增或更新商品组

`POST /api/product-groups` · super

### 请求

```json
{
  "name": "智能哑铃",
  "members": [
    {
      "id": "60444",
      "name": "米家智能哑铃"
    }
  ]
}
```

新增时省略 `id`。更新时提交返回的商品组 `id`、名称及完整成员列表。组名长度为 1 至 200 个字符，不能全为空白，按原字符串精确比较重名，空格及大小写有区别。成员 1 至 10000 个，不能重复或跨组占用。所有月份按商品组 ID 使用当前名称和成员。成员变更会影响历史销售汇总和达成率，已填目标值不变。请求体上限 1 MiB。

### 成功响应

```json
{
  "id": "d829f3a97b83102f3c2ec1257ef8264b",
  "name": "智能哑铃",
  "members": [
    {
      "id": "60444",
      "name": "米家智能哑铃"
    }
  ]
}
```

<a id="api-11"></a>

## 11. 删除商品组

`POST /api/product-groups/{id}/delete` · super

### 请求

将路径中的 `{id}` 替换为商品组 ID，例如 `/api/product-groups/d829f3a97b83102f3c2ec1257ef8264b/delete`。客户端须先提示将永久删除该组所有月份、所有渠道的目标。用户确认后提交 JSON。

```json
{
  "group_name": "智能哑铃",
  "confirm_delete_targets": true
}
```

缺少确认返回 400，名称与当前组名不一致返回 409 `GROUP_LIST_CHANGED`。商品组和对应的全部月度目标在同一个事务中删除，保留原始销售数据。

### 成功响应

HTTP 204，无响应体。

<a id="api-12"></a>

## 12. 查询目标

`GET /api/targets` · 登录

### 请求

查询参数 `month` 必填，格式为 `YYYY-MM`。例如 `GET /api/targets?month=2026-12`。

`items[]` 每行对应真实二级渠道与商品组的组合。`group_id`、`group_name` 是商品组 ID 和名称。目标尚未设置时四项值均为 `null`。`available_months` 按新到旧列出至少保存过一条目标的月份，可用于选择模板。没有数据时返回空数组。

### 成功响应

```json
{
  "month": "2026-12",
  "available_months": [],
  "orphan_targets": [],
  "items": [
    {
      "channel_level2": "米家",
      "group_id": "d829f3a97b83102f3c2ec1257ef8264b",
      "group_name": "智能哑铃",
      "targets": {
        "net_delivered_amount": null,
        "net_delivered_quantity": null,
        "net_valid_amount": null,
        "net_valid_quantity": null
      }
    }
  ]
}
```

<a id="api-13"></a>

## 13. 保存目标

`POST /api/targets` · super

### 请求

```json
{
  "month": "2026-12",
  "items": [
    {
      "channel_level2": "米家",
      "group_id": "d829f3a97b83102f3c2ec1257ef8264b",
      "group_name": "智能哑铃",
      "targets": {
        "net_valid_quantity": "10",
        "net_valid_amount": "1000",
        "net_delivered_quantity": "12",
        "net_delivered_amount": "1100"
      }
    }
  ]
}
```

`month` 必填，格式为 `YYYY-MM`。使用列表返回的 `channel_level2`、商品组 `group_id` 和 `group_name` 定位。首次设置须提供四项指标，后续可只传变更项。目标必须是非负数字字符串。每批至少一条，默认最多 10000 条，请求体上限 1 MiB。禁止重复组合及 SO、SI。成功返回本次提交的记录，包含各行全部四个指标。

从已有月份生成新目标时，先请求来源月和目标月，按 `group_id` 和 `channel_level2` 匹配，以目标月的名称和来源月已配置的指标生成可编辑草稿。保存时传目标月并附加 `"create_only": true`。如果该月已有任何目标，返回 409 `TARGET_MONTH_EXISTS`，整批取消。普通编辑可省略该字段。修改目标只影响该月。各月显示当前成员对应的真实渠道，并保留该组当月已有目标的渠道。新增组合需补齐目标后才能查看达成预览。

局部更新示例

```json
{
  "month": "2026-12",
  "items": [
    {
      "channel_level2": "米家",
      "group_id": "d829f3a97b83102f3c2ec1257ef8264b",
      "group_name": "智能哑铃",
      "targets": {
        "net_valid_amount": "1200.00"
      }
    }
  ]
}
```

下方响应对应首次设置。

### 成功响应

```json
{
  "items": [
    {
      "channel_level2": "米家",
      "group_id": "d829f3a97b83102f3c2ec1257ef8264b",
      "group_name": "智能哑铃",
      "targets": {
        "net_delivered_amount": "1100.00",
        "net_delivered_quantity": "12",
        "net_valid_amount": "1000.00",
        "net_valid_quantity": "10"
      }
    }
  ]
}
```

<a id="api-14"></a>

## 14. 导入目标

`POST /api/targets/import` · super

### 请求

使用 `multipart/form-data`，包含月份字段 `month`（例如 `2026-12`）和一个文件字段 `file`。CSV 无表头，依次为二级渠道、商品组名称、净有效量、净有效金额、净妥投量、净妥投金额。

```csv
米家,智能哑铃,20,2000,24,2200
```

按二级渠道和该月设置目标页返回的商品组名称精确匹配，不传商品组 ID。商品组改名后请重新导出模板。重复、重名、未知或不匹配的组合会使整批失败。返回导入行数、新增数、更新数和完成时间。需要最新列表时重新请求 `GET /api/targets?month=2026-12`。

### 成功响应

```json
{
  "completed_at": "2026-12-19T04:42:41.95774Z",
  "imported_rows": 1,
  "inserted_count": 0,
  "updated_count": 1
}
```

<a id="api-15"></a>

## 15. 达成预览

`POST /api/targets/preview` · 登录

### 请求

```json
{
  "month": "2026-12"
}
```

请求体上限 16 KiB。按所选月份的目标和当前商品组成员计算，组名和顺序与设置目标页一致，实际销售数据查询时计算。未设置目标时不沿用其他月份。商品组多选由前端处理。`total_count` 统计真实渠道与商品组组合数，`unset_count` 为未设目标的组合数。`status` 为 `empty`（无组合）、`incomplete`（有未设置项）或 `ready`（已配齐）。前两种状态返回 `items=[]`。

`items[].channels[]` 包含真实二级渠道和 SO、SI 汇总，`name` 是显示名称，`type` 分别为 `channel`、`so` 或 `si`。每个指标含目标、实际、环比和同比。无销售数据的值按零计算。`achieved` 表示实际是否达到目标。目标为零且实际非负时达成率为 `"100.00"`，实际为负则为 `null`。

仅本月返回 `time_progress` 对象，按上海时区含当天计算。当月 `below_expected` 按实际值 × 总天数 < 目标值 × 已过天数判断，避免舍入误差。其他月份 `time_progress=null`，未达标即为落后。

`month` 指定本期整月。与经营数据分析相同，`previous` 和 `year_ago` 可单独指定到日，不影响目标值、达成率或本月时间进度。`periods` 返回实际参与计算的三个日期区间。只有对比区间为单个完整自然月时，`previous_month` 或 `year_ago_month` 才返回对应月份，其他情况对应字段为 `null`。

自定义两个对比区间的示例

```json
{
  "month": "2026-12",
  "previous": { "start_date": "2026-11-01", "end_date": "2026-11-19" },
  "year_ago": { "start_date": "2025-12-01", "end_date": "2025-12-19" }
}
```

以下响应示例均使用默认联动。目标未配齐时的响应

```json
{
  "items": [],
  "month": "2026-12",
  "periods": {
    "current": { "start_date": "2026-12-01", "end_date": "2026-12-31" },
    "previous": { "start_date": "2026-11-01", "end_date": "2026-11-30" },
    "year_ago": { "start_date": "2025-12-01", "end_date": "2025-12-31" }
  },
  "previous_month": "2026-11",
  "status": "incomplete",
  "orphan_targets": [],
  "time_progress": {
    "elapsed_days": 19,
    "total_days": 31,
    "percentage": "61.29"
  },
  "total_count": 1,
  "unset_count": 1,
  "year_ago_month": "2025-12"
}
```

### 成功响应

```json
{
  "items": [
    {
      "channels": [
        {
          "metrics": {
            "net_delivered_amount": {
              "current": "517.40",
              "previous": "0.00",
              "year_ago": "0.00",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "2200.00",
              "achievement_pct": "23.52",
              "achieved": false,
              "below_expected": true
            },
            "net_delivered_quantity": {
              "current": "6",
              "previous": "0",
              "year_ago": "0",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "24",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            },
            "net_valid_amount": {
              "current": "500.00",
              "previous": "0.00",
              "year_ago": "0.00",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "2000.00",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            },
            "net_valid_quantity": {
              "current": "5",
              "previous": "0",
              "year_ago": "0",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "20",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            }
          },
          "name": "米家",
          "type": "channel"
        },
        {
          "metrics": {
            "net_delivered_amount": {
              "current": "517.40",
              "previous": "0.00",
              "year_ago": "0.00",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "2200.00",
              "achievement_pct": "23.52",
              "achieved": false,
              "below_expected": true
            },
            "net_delivered_quantity": {
              "current": "6",
              "previous": "0",
              "year_ago": "0",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "24",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            },
            "net_valid_amount": {
              "current": "500.00",
              "previous": "0.00",
              "year_ago": "0.00",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "2000.00",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            },
            "net_valid_quantity": {
              "current": "5",
              "previous": "0",
              "year_ago": "0",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "20",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            }
          },
          "name": "SO",
          "type": "so"
        },
        {
          "metrics": {
            "net_delivered_amount": {
              "current": "517.40",
              "previous": "0.00",
              "year_ago": "0.00",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "2200.00",
              "achievement_pct": "23.52",
              "achieved": false,
              "below_expected": true
            },
            "net_delivered_quantity": {
              "current": "6",
              "previous": "0",
              "year_ago": "0",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "24",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            },
            "net_valid_amount": {
              "current": "500.00",
              "previous": "0.00",
              "year_ago": "0.00",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "2000.00",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            },
            "net_valid_quantity": {
              "current": "5",
              "previous": "0",
              "year_ago": "0",
              "previous_change_pct": null,
              "year_change_pct": null,
              "target": "20",
              "achievement_pct": "25.00",
              "achieved": false,
              "below_expected": true
            }
          },
          "name": "SI",
          "type": "si"
        }
      ],
      "id": "d829f3a97b83102f3c2ec1257ef8264b",
      "name": "智能哑铃"
    }
  ],
  "month": "2026-12",
  "periods": {
    "current": { "start_date": "2026-12-01", "end_date": "2026-12-31" },
    "previous": { "start_date": "2026-11-01", "end_date": "2026-11-30" },
    "year_ago": { "start_date": "2025-12-01", "end_date": "2025-12-31" }
  },
  "previous_month": "2026-11",
  "status": "ready",
  "orphan_targets": [],
  "time_progress": {
    "elapsed_days": 19,
    "total_days": 31,
    "percentage": "61.29"
  },
  "total_count": 1,
  "unset_count": 0,
  "year_ago_month": "2025-12"
}
```

<a id="api-16"></a>

## 16. 只读 SQL 查询

`POST /api/sql/query` · 独立 token

### 请求

```json
{
  "token": "示例令牌",
  "sql": "SELECT product_id, sum(net_valid_quantity) AS qty FROM daily_sales GROUP BY product_id"
}
```

默认关闭。启用后使用 JSON 中的 `token` 认证，独立于登录 Cookie。请求体上限 64 KiB。只允许单条语句，在只读事务中执行，关闭外部访问。默认超时 30 秒，最多返回 10000 行。`columns` 按投影顺序提供列名和 DuckDB 类型，`rows` 中每行按相同顺序返回字符串或 `null`。`row_count` 为实际返回行数，`truncated` 表示是否还有未返回的行。

### 成功响应

```json
{
  "columns": [
    {
      "name": "product_id",
      "type": "VARCHAR"
    },
    {
      "name": "qty",
      "type": "HUGEINT"
    }
  ],
  "rows": [
    [
      "60444",
      "5"
    ]
  ],
  "row_count": 1,
  "truncated": false
}
```

<a id="api-17"></a>
## 17. 账号列表

`GET /api/accounts` 对所有已登录用户开放，按用户名排序，不含 super、密码和摘要。空列表仍返回 `items: []`。

```json
{"items":[{"username":"report_user","role":"viewer"}]}
```

<a id="api-18"></a>
## 18. 新增账号

`POST /api/accounts` 仅 super 可调用。成功返回 204。用户名去除首尾空白，1 至 64 个字符，区分大小写且唯一，禁止使用 super 及其大小写变体。角色只能为 viewer 或 operator。新增及重置的密码为 8 至 128 个字符，不允许全为空白。

```json
{"username":"report_user","role":"viewer","password":"示例初始密码1234"}
```

<a id="api-19"></a>
## 19. 重置密码

`POST /api/accounts/reset-password` 仅 super 可调用。成功返回 204 并注销该普通账号的全部会话。

```json
{"username":"report_user","password":"示例更新密码9876"}
```

<a id="api-20"></a>
## 20. 删除账号

`POST /api/accounts/delete` 仅 super 可调用。成功返回 204，删除普通账号及其全部会话。

```json
{"username":"report_user"}
```

<a id="api-21"></a>

## 21. 调整商品组顺序

`POST /api/product-groups/reorder` · super

```json
{"group_ids":["d829f3a97b83102f3c2ec1257ef8264b","4587bfe6b74b40eb9e31bf7116a0ea34"]}
```

按展示顺序提交所有商品组 ID，每个 ID 只能出现一次。空数组、空 ID、重复 ID 或额外字段返回 400。缺失或未知 ID 返回 409，需刷新列表再排序。服务器在同一个写事务内核对完整集合并按数组顺序生成唯一的正整数。成功返回 204，无响应体。并发保存相同商品组集合时，以最后一次成功提交的顺序为准。

<a id="api-22"></a>

## 22. 清理失效月度目标

`GET /api/targets` 与 `POST /api/targets/preview` 在响应中返回 `orphan_targets`，例如 `[{"month":"2026-12","rows":3}]`。该列表按月份倒序统计所有月份的失效目标，无异常时返回空数组。两个查询均为只读，失效行不参与模板、目标和达成率计算。

`POST /api/targets/cleanup` · super，无需请求体。

设置目标或达成预览检测到失效目标时，super 页面自动发起清理，其他账号只读提示。服务端在写事务内重新判断商品组 ID 是否存在，删除所有月份中 ID 不存在的目标。商品组改名、成员调整和渠道变化不会触发删除。删除后重建的同名组具有新 ID，旧组的目标会被清理。清理不修改销售数据。

成功返回 HTTP 200 和实际删除条数，重复执行无剩余失效目标时返回 0。

```json
{"deleted_rows": 3}
```

## 错误响应

按 `error.code` 处理分支，`error.message` 可供界面展示。只有新增日期冲突才带 `conflict_dates`。

```json
{
  "error": {
    "code": "DATE_CONFLICT",
    "message": "新增失败，以下日期已有数据，请改用覆盖模式。",
    "conflict_dates": [
      "2026-12-01",
      "2026-12-03"
    ]
  }
}
```

| HTTP | error.code | 场景 |
|---|---|---|
| 400 | VALIDATION_ERROR | JSON 或参数校验失败、文件内容不符合要求 |
| 400 | SQL_EXECUTION_ERROR | SQL 执行失败 |
| 404 | ACCOUNT_NOT_FOUND | 普通账号不存在 |
| 409 | GROUP_LIST_CHANGED | 商品组列表或待删除组名已变动，请刷新后重新确认 |
| 409 | ACCOUNT_EXISTS | 账号已存在 |
| 401 | UNAUTHENTICATED | 未登录或会话失效 |
| 401 | INVALID_CREDENTIALS | 账号或密码错误 |
| 401 | INVALID_SQL_TOKEN | SQL token 错误 |
| 403 | FORBIDDEN | 没有写权限 |
| 403 | INVALID_ORIGIN | 请求标记或来源校验失败 |
| 408 | SQL_QUERY_TIMEOUT | SQL 查询超时 |
| 409 | TARGET_MONTH_EXISTS | 创建新快照时目标月已有目标 |
| 409 | DATE_CONFLICT | 新增模式下发现已有日期 |
| 413 | FILE_TOO_LARGE | 上传超过限制 |
| 429 | RATE_LIMITED | 登录失败过于频繁 |
| 500 | INTERNAL_ERROR | 服务内部错误 |
| 503 | SQL_QUERY_DISABLED | SQL 接口未启用 |
