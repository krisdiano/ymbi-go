# YMBI Go

Go 1.25.5、Gin、sqlx 和 DuckDB。模块路径为 `github.com/krisdiano/ymbi-go`。提供 21 个 HTTP 接口，沿用 DuckDB 和 Nginx 的 `/api/` 路径。接口字段有变更，必须配套发布新版 Vue 前端。进程启动时加载 YAML，配置中相对路径相对于配置文件所在目录。

## 接口变更

完整请求和响应示例见 [HTTP 接口手册](docs/http-api.md)。旧客户端无法直接使用新版响应。

- 会话返回 `role`、`can_read`、`can_write` 和 `can_export`。销售导入结果从 `missing_dates` 判断是否有空洞。
- `GET /api/dimensions` 统一提供商品和渠道选项。商品及商品组成员统一为 `{id, name}`。商品组列表只返回 `items`，按优先级升序。super 在商品组管理页调整顺序后可统一保存。
- 第一次升级时，后端在事务中按原名称和 ID 顺序为旧商品组初始化唯一正整数 `priority`。新建商品组排在末尾，编辑时保留顺序。设置目标和模板按渠道、组顺序展示，达成预览按组顺序展示。所有月份使用当前商品组名称、成员和排序。
- 商品预览和达成预览支持分别传入 `previous`、`year_ago` 指定环比和同比日期范围。未指定的对比区间自动跟随本期，响应中的 `periods` 返回实际采用的日期。
- 经营分析返回 `summary`、`channels[].products` 及周期信息。日度趋势在同一接口传 `granularity: "day"`，至少选择一个商品组。默认环比取前一个等长周期，可指定环比日期。月度趋势通过 `group_ids` 选择当前商品组，默认全部已归组商品。每月返回真实渠道合计、二级渠道明细及 SO、SI 两个独立汇总。升级时同步发布前端，旧版趋势请求参数不再使用。
- 查询目标、保存目标、上传目标和达成预览都要求传入 `month`（`YYYY-MM`）。查询目标同时返回 `available_months`。目标保存使用 `group_id` 和 `group_name`，只返回本次提交的记录。目标导入返回统计信息，列表通过 GET 刷新。预览使用 `status`、`total_count` 和 `channels[].type`。

## 代码结构

- `cmd/server` 负责启动、依赖注入和优雅关闭。
- `internal/app` 负责 Gin 路由、Cookie、来源与权限校验、请求解析和 CSV 列映射。
- `internal/service` 编排登录、导入、经营分析、趋势、商品组及目标业务，决定事务范围。
- `internal/module` 计算周期、日期缺口、增长率、指标聚合和按时间进度的达成情况。
- `internal/domain` 定义业务模型、查询和事务接口。
- `internal/infra` 实现 DuckDB、sqlx、会话、维度缓存及 Appender。启动时使用嵌入的 schema.sql 建立缺失的表。
- `deploy` 包含 systemd unit、发布包 Makefile 和安装脚本。

## 本地开发

需要 Go 1.25.5 或更高版本和 CGO 编译环境。macOS 可使用 Xcode Command Line Tools。

```bash
cd ~/bi/ymbi-go
cp -n configs/accounts.example.yaml configs/accounts.yaml
chmod 600 configs/accounts.yaml
vim configs/accounts.yaml
test -e configs/local.yaml || sed "s/  salt: \"\"/  salt: \"$(openssl rand -hex 32)\"/" configs/config.yaml > configs/local.yaml
chmod 600 configs/local.yaml
make build
./output/ymbi-go --config configs/local.yaml --check-config
./output/ymbi-go --config configs/local.yaml
```

账号模板中的密码必须自行填写。只有 super 能导入和修改业务数据。默认会话 72 小时，监听 127.0.0.1:8001。默认使用独立的 data/sales.duckdb。敏感的本机配置请使用 configs/local.yaml 并通过 --config 指定。不要把真实密码或 SQL token 写进受版本控制的文件。

```bash
make test
make smoke
BI_TEST_LARGE=1 BI_V2_DLL="$PWD/../bi-backend-v2/bin/Debug/net10.0/BiBackend.dll" make smoke
```

HTTP 测试仅需 Python 3 标准库，使用临时账号、数据库和端口。最后一行可选，需要本地已编译 V2 和 dotnet，增加大文件覆盖导入和两版 34 组按新版结构转换后的业务结果对比。

## 在服务器编译和部署

在运行服务的 Linux 服务器上使用普通用户 `ymbjyx` 执行。需要 systemd、Go 1.25.5 或更高版本、GCC 和 G++。首次构建需要能够下载 Go 模块。Ubuntu 环境可这样准备。

```bash
sudo apt update
sudo apt install -y git build-essential curl openssl util-linux ca-certificates
go version
```

服务器源码目录为 `~/ymbi-go`。若尚未下载，可执行 `git clone https://github.com/krisdiano/ymbi-go.git ~/ymbi-go`。已有仓库直接进入目录。若从 V2 切换，请先按下一节备份并复制数据库。

```bash
cd ~/ymbi-go
git pull --ff-only && make deploy ORIGIN=http://183.11.220.32:6789
make status
curl -i http://127.0.0.1:8001/api/auth/session
```

`make deploy` 和 `make upgrade` 使用当前用户在服务器上编译，将程序和配置模板写到 `output/release/`，再通过 sudo 运行安装脚本并检查服务。直接部署无需打包、上传或解压。编译失败时不会进入安装步骤。源码目录中无需在 make 前加 sudo。

单独执行 `make` 只编译本机开发程序。仅在需要留存发布包时运行 `make release`，例如在 Linux amd64 上会生成 `output/ymbi-go-linux-amd64-YYYYMMdd.tar.gz`。发布包仍支持在同平台解压后执行 `sudo make deploy`。

首次安装 ORIGIN 应与浏览器地址栏的协议、主机及端口完全一致，不带路径。未登录的健康检查预期返回 401。已有账号和配置文件会保留。首次没有账号文件时生成 operator 和 super 随机密码，使用 `sudo cat /etc/ymbi-go/accounts.yaml` 在服务器查看。

- 可执行文件位于 /opt/bi/ymbi-go/ymbi-go
- 配置位于 /etc/ymbi-go/config.yaml，super 和初始账号配置位于 /etc/ymbi-go/accounts.yaml
- 默认数据库位于 /var/lib/ymbi-go/sales.duckdb
- 服务位于 /etc/systemd/system/ymbi-go.service

## 账号管理与升级

- super 始终从 `accounts.yaml` 认证。必须保留此配置，账号管理页不可查看或修改 super。普通账号由独立 DuckDB 文件中的 `auth_accounts` 表管理，默认文件为 `/var/lib/ymbi-go/sales.duckdb.auth.duckdb`，不挂载到 SQL 查询库。
- 首次启动仅导入一次非 super 配置账号。旧角色 admin 或未指定角色的普通账号转为 operator，用户名和密码不变。登录验证后建议从 YAML 清除普通账号的明文条目，保留 super。此后在「账号管理」新增、重置或删除。重启不会还原旧密码或被删除的账号。首次切换后用户需要重新登录。
- 所有登录账号均可查看普通账号和角色。只有 super 能新增、重置和删除。viewer 只读，operator 另可使用前端 CSV 导出。前端隐藏并拦截导出操作，用户仍能复制已返回的查询数据。SQL 查询使用独立 token。
- 部署脚本在旧配置缺少 `auth.salt` 或默认模板为空时生成一次随机值。手工部署时请自行设置，勿提交到 Git。普通账号摘要格式为 `MD5(UTF-8(password + salt))` 的小写十六进制。固定盐 MD5 抗离线猜测能力弱。公网使用 HTTPS，并保护好配置和备份。
- 备份时停服，保留业务库、账号库及各自的 WAL、`config.yaml` 和 `accounts.yaml`。请勿单独替换 salt，值不匹配会阻止启动。回滚到旧程序前检查旧版的账号配置，旧版不识别新账号库。若首次升级失败并自动回退，已生成的 salt 保存在对应 `previous.*/config-with-salt.yaml`，重试前恢复该配置。

## 首次从 V2 切换

部署脚本不会自动停止 V2 或复制生产数据。请先核对 V2 实际数据库路径、账号、来源列表和 SQL 查询配置。两个进程不能同时写同一个 DuckDB 文件。停止 V2 后备份数据库及存在的 WAL，保留原库以便切回。以下命令仅适用于 V2 使用 /var/lib/bi/sales.duckdb 且目标目录尚未部署的情况，在源码目录执行。

```bash
(
set -eu
src=/var/lib/bi/sales.duckdb
dst=/var/lib/ymbi-go/sales.duckdb
sudo test -f "$src"
sudo test ! -e "$dst"
sudo test ! -e "$dst.wal"
sudo systemctl stop bi-v2.service
sudo install -d -m 700 -o ymbjyx /var/lib/ymbi-go
sudo install -m 600 -o ymbjyx "$src" "$dst"
if sudo test -f "$src.wal"; then
  sudo install -m 600 -o ymbjyx "$src.wal" "$dst.wal"
fi
make deploy ORIGIN=http://183.11.220.32:6789
)
```

需要沿用 V2 账号时，可在首次部署前把原账号配置按模板放到 /etc/ymbi-go/accounts.yaml，确保 ymbjyx 可读。校验登录、数据概览、商品组和目标后，再停用 V2 开机启动。若需要切回，应先停止 ymbi-go，核对切换后产生的新增数据，再启用 V2。

## 后续升级

**升级前请停服，备份配置指定的 DuckDB 文件及存在的 WAL，并配套更新前端。** 新版删除接口会拒绝未确认同时删除目标的旧请求。回退旧程序时需要同步恢复升级前的数据库。

首次启动会在事务中移除 `monthly_target_catalogs` 表和 `monthly_targets.product_group_name` 列。保留已存目标的月份、二级渠道、商品组 ID 和四个指标，只有更早版本中无月份的目标才归入 `2026-12-01`。旧版删除商品组遗留的目标不参与查询。`super` 加载设置目标或达成预览时，页面将自动清理所有月份里商品组 ID 已不存在的目标，无需确认。即使重建了同名组，旧 ID 对应的目标也会被清理。其他账号只能看到提示。

月度目标以月份首日、二级渠道和商品组 ID 为联合主键。修改成员会重新计算各月实际销售和达成率，已填目标值保持不变。新出现的渠道与商品组组合需要补齐目标后才能查看达成预览。确认删除商品组时，后端在同一事务中删除该组所有月份、所有渠道的目标和商品组，保留销售记录。空白月份仍可套用已有月份的目标，CSV 仍为无表头六列。

在服务器的 Git 工作目录中拉取代码并升级。

```bash
cd ~/ymbi-go
git pull --ff-only && make upgrade
make status
```

`make upgrade` 与 `make deploy` 一样会先在本机编译。升级时更换程序和服务文件，按需补充 auth.salt，保留已有配置值和数据库。程序与 unit 会留在 /opt/bi/ymbi-go/previous.*。重启或健康检查失败时尝试自动恢复上一版程序和 unit，不回滚数据库。首次安装没有上一版可恢复。可通过 `make logs` 查看日志。

变更配置或新增允许来源后执行 `sudo systemctl restart ymbi-go.service`。若使用 HTTPS，设置 auth.cookie_secure 为 true。SQL 接口默认关闭，启用时需设置 sql_query.enabled 和独立 token。它能查询全库，建议限定可信访问来源。请求使用单条语句、只读事务、关闭外部访问、超时和返回行数限制。

Nginx 可沿用 6789 到 127.0.0.1:8001 的反向代理，文件上限建议 110m，proxy_read_timeout 和 proxy_send_timeout 为 300s。导入支持 100 MiB，新增拒绝已有日期，覆盖仅替换文件中出现的日期。同一商品 ID 在文件内和已有记录中必须名称一致，允许多条同名销售记录。商品和渠道缓存按需刷新，默认最长滞后 5 分钟。
