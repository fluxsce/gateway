# 更新日志

本文件记录了本项目的所有重要变更。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.0.0/)，并遵循 [语义化版本](https://semver.org/lang/zh-CN/) 规范。

## [Unreleased]


## [3.6.0] - 2026-12-23

### 修复
- **登录语言包不再携带测试账号口令**：`hub0001` 中英文 i18n 删除 `login.testAccount`。生产静态资源未登录即可下载，原先能读到 `admin / 123456`。重新构建并发布前端后，旧哈希文件应随缓存失效。
- **Oracle 初始化工具市场按钮失败**：`HUB_AUTH_RESOURCE.sql` 里 hub0010 的 8 个按钮原先写成一条多行 `INSERT ... VALUES`，Oracle 不支持，启动报 `ORA-00933`。现改为与其它按钮相同的单行插入。Vastbase Oracle 兼容模式同步修改。已执行过失败初始化的库，重新部署脚本后再启动即可。
- **各库建表脚本补齐当前列和访问日志字段长度**：新建库的 `CREATE TABLE` 现已包含 `mustChangePwd`、路由后端/重定向/Mock 列、静态托管扩展列。访问日志 `serviceDefinitionId` / `serviceName` 按方言加长：Oracle、Vastbase、Vastbase Oracle 为 1000；SQL Server 为 1000 / 450；MySQL 在表脚本末尾加长，服务名索引改用前缀，避免 utf8mb4 超长。启动不执行 `init.sql`，加长语句写在对应表脚本里。历史库仍靠原来的 `ALTER` 升级。
- **启动初始化对已有表、列、索引改为先查再跳过**：程序每次启动都会执行目录下全部脚本，包括 `patch_*.sql`。建表、建索引、补列在对象已存在时原先会打出错误日志。现按方言查系统表，已存在或索引已不在则跳过，不再先执行再报错。SQL Server 带 `IF COL_LENGTH` / `IF OBJECT_ID` 的语句同样处理。漏网的已存在错误在启动脚本上下文里记为信息，不再记错误。

## [3.5.9] - 2026-12-22

### 新增
- **非容器化 Linux 一键升级脚本**：`scripts/deploy/upgrade-service-linux.sh` 支持 systemd 与看门狗两种部署。停服后备份整个 `configs/`、解压覆盖安装包、还原现场配置、`chown` 给运行用户再启服。配置备份落在 `backup/upgrade-configs-*.tar.gz`。用法见 [安装部署](docs/zh-CN/03-安装部署.md#升级)。

### 修复
- **异步转发开启报文记录时主表也记下请求体和响应体**：入队接单原先直接读完正文并回 202，没有走同步转发的 `CommitBody`，主表 `requestBody` / `responseBody` 为空，网关日志「报文体关键字」搜不到异步请求。现按实例日志配置在接单时写入完整入队正文和实际回给调用方的响应；截断仍在写库。后台投递的后端追踪报文不变。
- **异步转发主表后端状态码有时仍是 0**：接单时主表先入写入队列，投递完成后的 UPDATE 只重试约 0.7 秒，默认刷盘间隔 5 秒，行还没落库就放弃。详情读从表所以 200/413 正常，列表读主表仍是 0。现先记下待回填状态，主表落库时套上；行已在库中只 UPDATE 一次。插入窗口里才到达的状态，落库后再补一次 UPDATE。

## [3.5.8] - 2026-12-16

### 修复
- **隧道客户端报 invalid token 但页面 Token 已改对**：服务端认证原先只用启动时内存里的令牌，控制台改服务端 Token 后运行中实例不刷新；配置重载也误用旧内存配置。现认证前按库中最新 Token 校验，保存服务端配置时热更新运行中认证项，重载改为读库。TokenAuth=`N` 时跳过令牌校验；两端比对前去掉首尾空格。
- **隧道客户端改服务端地址不生效**：连接失败后实例仍留在内存缓存，再次「连接」继续用旧 `serverAddress/serverPort`（列表已是 `7000`，实际仍拨 `7500`）。现每次启动前强制读库刷新连接配置；保存客户端时同步到缓存，自动重连沿用内存中的最新配置。
- **隧道客户端认证一直等到超时**：`RegisterClient` 已持写锁时又调用 `effectiveAuthConfig` 二次加锁，服务端死锁无法回认证响应，客户端报 `wait response timeout after 30s`。现注册阶段不再重复加锁校验（认证在握手阶段已完成）。
- **隧道管理器持锁做网络启动/停止**：客户端/服务端 Manager 的 Start、Stop、StartAll，以及 `UnregisterClient` 停代理，改为先改缓存再释放锁，避免长时间占锁或回调二次加锁。
- **隧道启动失败提示撑破顶部弹窗**：接口错误原先带上 `HubError` 源码路径与长堆栈。启动/停止等接口改为返回用户可读文案；认证失败给出中文操作提示。前端 toast 去掉 `(at …)` 并截断过长文本。

### 新增
- **隧道控制面与对外口支持 TLS，证书在控制台上传**：隧道服务端（hub0060）可开启控制面 TLS，并上传 PEM 证书/私钥（可选 CA）；内容写入库表 `tlsCertContent` / `tlsKeyContent` / `tlsCaContent`，文件名写入对应 `tls*File` 字段。动态服务 `https` 或 `useEncryption=Y` 时，对外 RemotePort 共用该证书终结 TLS。静态映射（hub0061）可单独开启对外 TLS 并上传本服务证书。客户端（hub0062）开启控制面 TLS 后，自签场景可上传信任 CA；公有 CA / 系统信任可留空。运行时优先读 PEM 内容，兼容旧的本地路径配置。默认 `tlsEnable=N`，未改配置的历史实例行为不变。已有库需执行各方言脚本 `scripts/db/*/patch_tunnel_tls_upload_20261215.sql`（mysql、sqlite、oracle、sqlserver、vastbase、vastbase_oracle），并先于新二进制发布；新建环境直接用更新后的 `HUB_TUNNEL_SERVER` / `HUB_TUNNEL_STATIC_SERVER` / `HUB_TUNNEL_CLIENT` 建表脚本即可。

### 修复
- **隧道客户端控制连接重连不再堆积处理协程**：控制连接断开或重连时，旧的 `messageProcessLoop` 原先不会随连接退出，线上曾因此堆积数万协程、抬高进程内存。现按连接世代（`generation`）取消旧循环；`beginGeneration` 在开新世代前结束旧世代。该泄漏出在隧道客户端代码路径；同一进程里同时跑隧道服务端与客户端时，表现会像服务端机器内存异常升高。

### 变更
- **隧道 TLS 表单改为证书上传并区分控制面与对外口**：服务端、静态映射、客户端不再要求填写服务器本地证书路径。启用 TLS 后才展示上传区；文案区分「控制面 TLS」与「对外 TLS」，避免误以为打开控制面 TLS 会自动让业务端口变成 HTTPS。

## [3.5.7] - 2026-12-10

### 新增
- **非 root 用户可以后台运行，进程挂了或机器重启后会再拉起**：`scripts/deploy/start.sh` 以当前用户启动看门狗，不需要 root。gateway 进程退出，或控制台探活连续失败，看门狗再把它拉起。`start.sh` 把 `@reboot` 写进当前用户的 crontab，机器重启后先拉起看门狗；只有 `run/enabled` 还在才会启动进程。`stop.sh` 先删掉这个标记再停看门狗，所以开机任务还在时，已经停掉的进程不会在重启后自己起来。`restart.sh` 只重启 gateway。`status.sh` 查看看门狗、进程、探活和开机任务。探活默认读 `configs/web.yaml` 的控制台端口（`12003` `/health`）。端口小于 1024 时仍要事先授予 `CAP_NET_BIND_SERVICE`。
- **看门狗捕获的日志不会把磁盘写满**：`logs/watch.log` 和 `logs/stdout.log` 默认各保留 20MB。超出后只把末尾留到同名 `.1`，再把原文件截成 0。这两份文件都是追加打开的，改名后旧的文件描述符仍会往原来的 inode 写，所以在原文件上截断。`GATEWAY_LOG_MAX_BYTES` 可以改这个上限。每个名字只留一份 `.1`，不会不断生成新文件。

### 修复
- **创建用户未填部门时写入默认部门**：创建页不展示部门 ID，提交的是空字符串。Oracle 把空字符串存成 `NULL`，`HUB_USER.deptId` 又是 `NOT NULL`，插入报 `ORA-01400`。现在空部门写成 `D00000001`，与初始化管理员相同。编辑时如果没带部门，沿用库里已有的值。

## [3.5.6] - 2026-12-09

### 新增
- **服务代理可以异步转发**：路由元数据 `asyncForward` 为 `Y` 时，安全、认证、限流和路由过滤器通过后，把请求快照写入 `HUB_GW_ASYNC_FORWARD`，写入成功才按 `asyncStatusCode` 返回，未配置时是 202。`asyncResponseBody` 非空时按这份报文回给调用方，合法 JSON 用 `application/json`，其它用文本；报文里的 `${traceId}`、`${path}` 会换成这次请求的值。报文留空时仍返回 `code` 为 `ACCEPTED` 的默认 JSON。报文最长 32KB。转发策略页按异步转发、超时与重试、路径与协议分组。队列不可用或写入失败返回 503，不会假装已经接受。请求处理到这里结束，不在网关实例里再起消费协程。进程单独启动工作器，实例只登记当前代理；工作器按已登记实例抢占 `pending` 行并投递。正在投递的节点超过任务超时后，其它节点可以接上未完成的行。投递失败最多再试 2 次，然后记为 `failed`。调用方拿不到后端状态码和正文。投递拿到上游 HTTP 状态码后，按同一条 traceId 回填访问日志的后端状态码和后端耗时，并把总耗时加上这段后端耗时，网关返回给调用方的状态码不变。连接失败、没有 HTTP 状态码时这一列仍为空，错误记在后端追踪里。返回接单状态码时访问日志已经按这次请求落库；稍后的后端追踪使用同一条 traceId，并按该实例的日志配置记录报文。请求体随快照写入队列，MySQL 使用 LONGTEXT。WebSocket 仍同步升级。静态、重定向和 Mock 不能打开这个开关。已有库需要执行新的 `HUB_GW_ASYNC_FORWARD` 建表脚本。
- **异步转发队列按完成时间清理**：环境设置「归档策略」增加「异步转发」保留天数，默认 7 天。只删除状态为 `done` 或 `failed`、且 `finishTime` 早于截止时间的行。待投递和投递中的任务保留。
- **异步转发工作线程在环境设置里调整**：环境设置新增「异步转发」，填写工作线程数，范围 1–32，默认 4。保存后约一秒内，各节点按 default 租户的这份设置增减线程，不读配置文件，也不用重启。多个线程可以同时投递不同的行；同一行仍只有一个更新成功的线程能接走。
- **控制台可以查看异步转发任务**：网关管理下新增「异步转发」。列表按状态、追踪 ID、实例筛选，详情给出方法、地址、请求头和正文字节数，不把正文带回浏览器。页头左侧是各状态占比的环形图，右侧是工作线程和四种状态的数量卡片。已有库执行 `patch_auth_resource_20261209_hub0024.sql` 后，重新登录才能看到菜单。
- **集群异步任务可以按内存或 Redis 互斥**：`lease.Exclusive` 抢键 `lease:<任务名>`，没抢到则本轮不执行。默认缓存是 Redis 时，连到同一实例的节点共用这一把键；默认是内存或还没配缓存时，只约束本进程。持有期间按有效期的三分之一续期。值里记下节点 ID、首次抢到的时间和一次性 token，续期只延长过期时间。`lease.Current` 读出持有节点，并用当前时间减去开始时间得到已运行时长。Redis 集群上的续期和释放只操作这一把键。进程被直接停掉时，新节点等到键过期再接上。

## [3.5.5] - 2026-11-06

### 变更
- **控制台页面和接口共用一个前缀**：管理端接口从 `/gateway/hubxxxx`、`/gateway/user/login` 改到 `web.frontend.prefix` 下的 `/api`。默认是 `/gatewayweb/api/hubxxxx`，登录是 `/gatewayweb/api/user/login`。旧的 `/gateway` 不再转发；打到这个前缀上的请求返回 JSON 404，不再回控制台首页。控制台、手册 `/gatewayweb/docs` 和接口因此可以只反代 `/gatewayweb`。数据面端口、`web.health.path`（默认 `/health`）、服务注册里的 contextPath、隧道的 TCP 地址不走这条 HTTP 前缀。
- **一份前端包可以挂在同一域名的外层路径下**：生产构建不写死 `/test`、`/pro`。浏览器打开 `/test/gatewayweb` 或 `/pro/gatewayweb` 时按地址栏补上基准路径，静态资源、路由和接口跟着走。进程内 `web.frontend.prefix` 仍是 `/gatewayweb`。Nginx 去掉外层后再转到 `/gatewayweb/`，`location` 和 `proxy_pass` 都要带尾斜杠。
- **控制台前后端一起升级**：只换后端时，旧页面仍请求 `/gateway/...`，接口已不存在。只换前端时，新页面请求 `/gatewayweb/api/...`，旧进程没有这些路由。已经把整个 `/gatewayweb` 反代到控制面端口的，浏览器仍从原来的 `/gatewayweb` 打开，已有登录 Cookie 的名称和路径不变。库里菜单的 `resourcePath`（如 `/gateway/gatewayInstanceManager`）不参与页面跳转，不用改数据。Swagger 注释里的 `/gateway/...` 只是注解，请求不走那里。直接调用旧管理端地址的脚本需要改到 `/gatewayweb/api/...`。同一域名上的 `/test` 和 `/pro` 仍共用路径为 `/` 的登录 Cookie。

## [3.5.4] - 2026-11-04


### 新增
- **打开温度采集后写入传感器读数**：`app.metrics` 的 `temperature` 仍默认关闭。打开后，每轮采集读取温度传感器并写入温度日志。读数超出 -40°C 到 150°C 的丢掉。平台不支持或读取失败时不写温度日志，其它指标照常采集。传感器没有给出阈值（小于等于 0）时，高阈值和严重阈值留空。

### 修复
- **Redis 集群使用示例里的 password**：集群连接原先只读 `cluster_password`。`database.yaml` 的集群示例和照着改的配置写的是 `password`，认证密码没有带上。现在 `cluster_password` 为空时用 `password` 连接。两边都写时仍以 `cluster_password` 为准。
- **服务列表显示静态节点数**：服务定义列表的「服务节点」原先固定显示 0。现在按该服务下启用的静态节点计数。关掉节点管理窗口后列表会刷新。
- **记录响应体时后端耗时停在收完响应**：开启记录响应体或复制响应体后，网关先把后端响应整包读入，再写给调用方。后端耗时原先停在写完调用方之后，把回写时间也算进后端。现在停在响应体从后端收完的时刻，回写记入网关耗时。总耗时不变。未开启记录、走流式转发时，读和写仍在同一次复制里，计时方式不变。
- **监控按采集间隔计算当前负载**：CPU 总使用率、用户态、系统态、空闲、iowait、硬中断、软中断改为相邻两次采样的差值，不再用开机至今的累计时间。已有上次样本时，这段差值就是整个采集间隔；第一次没有基线，先采样约 1 秒，之后不再每次阻塞 1 秒。`nice` 计入用户态，`steal` 计入总使用率。网关进程的 CPU 占用同样按这段时间计算，再除以逻辑 CPU 数，限制在 0–100，不再使用进程启动至今的平均值。虚拟内存和交换内存随同一次读取写入。进程总数按进程列表计算，读不到状态的进程仍计入总数，Windows 上不再把进程数记成 0。
- **磁盘和网络速率在计数器回绕时记 0**：累计字节变小（回绕或设备重置）时，这一轮速率记 0，不再把回绕减出来的极大值当成速率。磁盘 IO 只统计整盘：`nvme0n1`、`mmcblk0`、`sda` 保留，分区 `nvme0n1p1`、`mmcblk0p1`、`sda1` 不计入。`loop`、`ram`、`zram` 和软盘不进磁盘 IO。
- **登录用户数不再在读失败时写成 1**：读不到登录用户或人数为 0 时记 0。Windows 上该接口未实现时，数量是 0。
- **Windows 网卡不再被标成回环**：`Local Area Connection`、`以太网`、`Ethernet` 记为以太网，`Wi-Fi` 和名字里带无线的记为无线。回环只认 `lo`、`lo0` 以及名字里带 `loopback` 的接口。

## [3.5.3] - 2026-10-30

### 修复
- **Vastbase Oracle 兼容模式能读出日期时间**：A 模式的 `DATE`、`TIMESTAMP` 类型 OID 不在 openGauss 驱动表里，查询结果是文本字节。`SELECT *` 的列比结构体字段多时，这些字节写不进 `time.Time`，登录查 `HUB_USER` 会报「查询用户失败」。现在与 SQLite 的文本时间用同一套解析。驱动直接返回 `time.Time` 或字符串的库仍走原来的分支。

## [3.5.2] - 2026-10-30


### 修复
- **占位符不再改写字符串和注释里的问号**：Vastbase、Oracle、SQL Server 把语句里的 `?` 编成 `$1`、`:1`、`@p1` 时，单引号、双引号、反引号、方括号标识符以及 `--`、`/* */` 中的问号保持原样。参数值里的问号本来就不参与改写。

### 变更
- **可连接 Vastbase**：`database.yaml` 增加 `vastbase` 连接。驱动用 openGauss 的 Go 连接器，能处理 sha256 口令。连上后读取 `sql_compatibility`。`PG` 用 `scripts/db/vastbase`（`$1`、`LIMIT/OFFSET`、`NOW()`），脚本由 MySQL 转来。`A`（Oracle 兼容）用 `scripts/db/vastbase_oracle`（由 Oracle 脚本转来），分页和分批删除用 `OFFSET/FETCH` 与 `ROWNUM`，时间函数用 `SYSDATE`，占位符仍是 `$1`。配置驱动名保持 `vastbase`。`A` 模式把空字符串存成 `NULL`，`VARCHAR` 按字节计数。和 MySQL 对过字段后，`scripts/db/oracle` 与 `scripts/db/vastbase_oracle` 的调度器表都补上 `extProperty`、`reserved4` 到 `reserved10`，服务器 MAC 地址改为 `VARCHAR2(50)`。

## [3.5.1] - 2026-10-30

### 变更
- **路由、代理和服务名称限制字符**：路由名称、代理名称、服务名称只能包含字母、数字、下划线和横杠。已有名称不符合时保留原文并提示，不会把输入清空。节点地址仍可填写域名和 IP。
- **新建代理服务默认不重试**：最大重试次数默认 0。已有服务仍按各自保存的次数。
- **路由备注放在基本信息**：路由配置在基本信息末尾填写备注，列表在名称后显示备注。代理配置和代理节点的备注仍在基本信息里。代理服务已有服务描述，备注仍在「其他」页，列表不另加备注列。
- **网关日志选择路由时显示备注**：日志查询打开路由列表，名称后面带出该路由的备注。

### 修复
- **调用方断开和代理总超时用状态码区分**：出站请求在收到响应头之前被取消时，调用方一发出就中断，或一直等到自己超时再断开，都记 **499**。调用方还在等待、代理总超时先到，记 **504**。连接失败等其它错误仍是 **502**。调用方已经断开时不再重试，也不会再被引擎补成 **404**。错误原文仍保留目标地址和 `context canceled`。提前结束时「已重试 N 次」按实际再发出的次数填写。调用方断开不写入节点熔断，既不记成功也不记失败。实例读超时关掉进来的连接时同样记 **499**。

## [3.5.0] - 2026-10-26

### 新增
- **路由 Mock 后端**：路由后端可选「Mock」。同页填写 100–599 状态码、Content-Type 和响应体。命中后在安全、跨域、认证、限流和路由过滤器之后直接写出正文并结束链路，不转发服务，也不读本机目录。Content-Type 留空为 `application/json; charset=utf-8`；正文为 UTF-8，最长 64KB；1xx、204、304 不能带正文。响应带 `Cache-Control: no-store`。`HEAD` 只写状态码和 `Content-Length`。访问日志代理类型为 `mock`。已有库重启后由 `HUB_GW_ROUTE_CONFIG.sql` 补 `mockStatus`、`mockContentType`、`mockBody`。
- **工具市场（hub0010）**：内置 JSON 格式化、时间戳、Base64、JWT 解码。安装和配置按当前用户保存。角色在权限目录里授予 `hub0010` 以及 `hub0010:tool:{工具}` 后才能看到对应工具；安装、卸载、保存配置分别需要 `hub0010:install`、`hub0010:uninstall`、`hub0010:config`。已有库执行 `patch_auth_resource_20261026_hub0010.sql`，并确认已有表 `HUB_TOOL_INSTALL`。

## [3.4.9] - 2026-10-13

### 修复
- **启用全局过滤器开关会生效**：路由配置 `enableGlobalFilters` 为 `N` 时，实例级过滤器不装配、不执行。未写该字段或值为 `Y` 时仍执行，与库默认值和原先行为一致。路由级过滤器不受这个开关影响。
- **实例级前缀剥离能加载空的路由 ID**：`routeConfigId` 存的是空字符串，加载条件原先只认 `NULL`，这条配置不会进网关。现在空字符串和 `NULL` 都按实例级过滤器加载。前置仍在路由匹配前执行，后置时机不变。节点路径不是根路径、且前缀剥离已经改过请求路径时，把剩余段接在节点路径后面。访问日志仍记进网关的原路径。

## [3.4.8] - 2026-10-13

### 修复
- **前缀剥离过滤器能读到页面保存的前缀**：页面把前缀写在 `stripConfig.prefix`。过滤器原先只读顶层 `prefix`，前缀一直为空，请求路径不会改。现在与请求头、查询参数一样，在过滤器内先读 `stripConfig.prefix`，没有该对象时再读顶层 `prefix`。空前缀和根路径 `/` 在创建过滤器时失败，该路由或全局过滤器加载失败。剥离按路径段进行：前缀 `/api` 把 `/api/users` 变成 `/users`，不会把 `/apix` 剥成 `/x`。执行时机使用配置里的 `filterAction`。

## [3.4.7] - 2026-10-13

### 变更
- **过期日志按条件直接分批删除**：访问日志按 `gatewayInstanceId` 加 `gatewayStartProcessingTime` 删除，走 `(gatewayInstanceId, gatewayStartProcessingTime)`。后端追踪按本配置的 `tenantId` 加 `requestStartTime` 删除，走 `(tenantId, requestStartTime)`，不再先查主表。默认每批 1000 行。从表没有实例字段，同一租户里保留天数更短的实例会清掉该租户更早的后端追踪。ClickHouse 仍按日期整分区删除。
- **新装日志库不再建用不上的索引**：访问日志去掉时间加路由、时间加服务、客户端 IP 这三条；后端追踪去掉服务、单列时间、状态、`addTime`。已有库不执行 `DROP INDEX`，这些索引还在。新装会补主表 `(gatewayInstanceId, gatewayStartProcessingTime)` 和从表 `(tenantId, requestStartTime)`。
- **Mongo 日志不再建 TTL**：过期由应用清理删除。启动仍只对齐 `HUB_GW_ACCESS_LOG` 与 `HUB_GW_BACKEND_TRACE_LOG`。最小集都建成功后，删掉这两张集合上其余索引，包括原来的 `idx_ttl_cleanup`。保留默认 `_id_`，以及主表 `idx_tenant_trace`、`idx_instance_time`，从表 `idx_tenant_trace`、`idx_tenant_time`。有一条没建成功时这一轮不删旧索引。
- **推送到 main 且版本一致时自动发布**：根目录 `package.json` 的 `version` 与更新日志第一条正式版本相同，且 GitHub 上还没有该版本 Release 时，自动打包、推镜像并创建 Release。说明取该版本条目；为空则由 GitHub 按提交生成。版本不一致或已经发布过则跳过。手动触发不创建 Release，也不移动 `latest`。

## [3.4.6] - 2026-09-28

### 修复
- **采集节点被清掉后按采集周期补回**：`HUB_METRIC_SERVER_INFO` 原先只在启动时插入一次。进程退出或集群心跳清理把行删掉后，要等下次启动才出现。现在每一轮采集按 `(tenantId, metricServerId)` 更新；行不在就重新插入，并把 `activeFlag` 设回 `Y`。进程已经退出时不再补。
- **指标单次采集超时改为采集间隔的一半**：CPU、内存、磁盘、网络、进程、系统信息原先各固定 5 秒，容器里读主机信息容易 `context deadline exceeded`。现在用 `app.metrics.collect_interval` 的一半。默认间隔 60 秒，超时 30 秒。CPU 使用率采样约 1 秒，间隔的一半需要大于该值。

## [3.4.5] - 2026-09-24

### 修复
- **Mongo 日志库连不上不再挡住网关启动**：`mongo.enabled` 且某条连接校验失败、地址不通或认证失败时，记错误并跳过该连接，进程继续听端口。单次拨号不超过 5 秒，配置里的选主超时更短时用配置。失败的连接每 30 秒重试一次，连上后访问日志写入器和索引对齐会接着用默认连接。配置文件打不开或 `mongo` 段无法解析时仍只记错误，不退出进程。

## [3.4.4] - 2026-09-24

### 新增
- **网关实例右键可看集群端口**：在某一行上右键，只探测这个实例在各存活节点上的监听口。窗口按节点画出探活结果，并显示节点 ID，不用实例表里会被覆盖的健康标记。公用接口只收模块自己的请求参数，按钮也按该模块单独校验。其它监听页登记自己的按钮和端口查询后即可挂上。

### 变更
- **集群节点自行登记**：去掉 `app.cluster.node_id`。集群和采集共用 `GetNodeId()`。进程启动后写入 `HUB_CLUSTER_NODE` 并刷新心跳，退出时删除自己的行。心跳过期的节点会从集群表和采集节点表清掉，曲线历史仍按保留天数清理。
- **列表每页条数改由 Web 访问设置控制**：环境设置「Web 访问」增加默认每页条数（缺省 20）和每页上限（缺省 200，不能超过代码上限 200）。登录响应带上这两项，列表下拉档不超过上限。请求未传 `pageSize` 时用租户默认值，超过上限时收成允许的最大值。默认仍是 20。网关日志查询的绑定上限同步为 200。

### 修复
- **集群端口右键能读到当前实例**：页面用表单提交的实例 ID 会参与探测。没有节点时，空状态在窗口中居中。
- **集群心跳没写上时不清理采集节点**：本轮登记失败就跳过清理，避免库短暂不可用时把 `HUB_METRIC_SERVER_INFO` 整表删掉。心跳更新碰到的行已被删掉时改为重新插入。
- **列表请求与后端分页字段对齐**：配置列表改为传 `pageIndex`。监控曲线固定查第一页，不跟服务器列表翻页走。
- **实例树都列出停用实例**：代理配置与路由配置的实例树都不再按启用状态过滤，停用实例仍可搜到。过滤器顺序相同时先把更大的顺序号后移再插入，避免撞号。导出超过 10 万条时直接失败，不返回半份数据。
- **选择器按页查询并标明总数**：服务定义、网关实例、过滤器不再一次装进下拉。本页之外的记录仍在库里，界面显示共多少条；搜索没有命中时写明没有匹配，加载失败不再显示成暂无。过滤器上移下移由服务端找相邻项。实例搜索同时匹配名称、地址和端口。过滤器统计和导出按全量计数，不再只算第一页。
- **进程退出不再回写服务中心实例状态**：`HUB_SERVICE_INSTANCE` 按租户、实例名、环境共用一行，没有 Pod 身份。滚动发布时旧 Pod 把这一行写成 `STOPPED` 或 `ERROR`，会盖住新 Pod 的 `RUNNING`。进程已进入停止流程时只停监听，不落库。管理面或集群事件主动停止时进程仍在运行，仍会写成 `STOPPED`。
- **进程退出时 context 取消不再记成 SQL 错误**：收到停止信号后，`appContext` 仍用来停后台循环。服务中心状态回写、集群、隧道和告警改走独立的 10 秒关闭上下文。只有进程已在停止且错误是 `context.Canceled` 时，数据库日志降为 info。清理超时、连接失败和 SQL 错误仍按 error 上报。

## [3.4.3] - 2026-09-22

### 修复
- **发布包打开控制台不再因代码块分包启动失败**：生产构建把 `RsCodeBlock` 拆进 CodeMirror 包，行高亮 `code-block-highlight` 留在 niuma-ui 包，两个包互相引用。页面一加载 niuma-ui，Vue 的组件包装函数还没初始化，报 `Qu is not a function`。现在按 `code-block`、`code-editor`、`prose-editor` 整目录与 `@codemirror` 打在一起。niuma-ui 不用重新发版。
- **启动脚本删索引时索引已不在不再当失败重试**：MySQL `DROP INDEX` / `DROP KEY` 遇到 1091（`Can't DROP ... check that column/key exists`）表示索引已经不在，现状和语句目标一致。原先记成失败，下次启动再执行并打出 `SQL执行错误`。现在在脚本初始化里记为 `ALREADY_EXISTS` 并跳过。删列、删约束的 1091 仍按失败处理。

## [3.4.2] - 2026-09-22

### 修复
- **Mongo 日志查询空结果不再把时间窗扫两遍**：附加条件不单独建索引。有命中时按时间倒序读满一页就停，所以多带几个字段仍然很快；一条都没有时会把该实例的时间窗读完，原先接着 `CountDocuments` 再读一遍。本页不满（含 0 条）时不再计数。
- **日志详情里报文和 Header 可以复制**：详情对话框中的代码块「复制」原先没有写入剪贴板。临时输入框改挂在当前对话框内，并在点击当下同步复制。只读代码块仍可选中正文。
- **启动脚本不再反复执行已存在的对象和数据**：表、列、索引、约束或种子数据已经在库里时，语句会报「已存在」。原先记成失败，下次启动再跑一遍，运维每次都能看到同一批错误。现在记为 `ALREADY_EXISTS`，之后直接跳过。真正失败的语句仍会重试。

## [3.4.1] - 2026-09-21

### 新增
- **环境设置可查看系统健康**：hub0009 增加「系统健康」页签，探测本进程已装配的平台库、ClickHouse、Mongo 与缓存。未加载的依赖记为未配置，不把整体打成异常。ClickHouse / Mongo 可看逻辑库名、系统表或集合、期望索引（含默认 `_id_`，倒序字段标 `desc`）是否就绪。失败只回分类文案，不回主机、账号或口令。进程探活仍走 `web.health.path`。

### 修复
- **升级后 Mongo 建索引不再卡住启动**：系统日志集合索引对齐改到后台（最长 2 小时），已有同名索引直接跳过，不再在听端口前同步 `CreateIndex`。百万级 `HUB_GW_ACCESS_LOG` 首次补齐仍可能较久，进程可以先起来。ClickHouse 建表失败仍只记警告，不挡启动。

## [3.4.0] - 2026-09-20

### 修复
- **管理端下线后 INTERNAL 不再转发该节点**：`UpdateNode` 先写本机再写活视图；叠 Redis 时若本机/事件的心跳更新，保留已下线的 `Status`，避免旧 UP 正文盖回。发现已无健康节点时清掉 `lastGood`，避免 45 秒兜底再打到已下线地址。
- **日志查询服务名称跟当前实例**：服务选择改走 `queryServiceDefinitions` 并带上 `gatewayInstanceId`，不再列出其它实例的服务。换实例时清空已选路由名和服务名。

## [3.3.9] - 2026-09-20

### 优化
- **后端追踪补发现方式**：从表写入已有的 `loadBalancerStrategy` / `loadBalancerDecision`（INTERNAL/STATIC、选中节点、候选数、`lastGood`）。选点失败每次尝试也写一条从表，主表字段与转发路径不变。群发仍一服务一条，决策跟这次调用走。

## [3.3.8] - 2026-09-20

### 新增
- **内嵌服务中心 3.0**：`internal/servicecenterv3` 按中心实例隔离命名、配置与双向流。启动只读库中 `HUB_SERVICE_INSTANCE` 已启用行，后台 `StartAll` 不挡住进程。数据面唯一 RPC 是 `ServiceCenterStream.Connect`，并继续注册旧路径 `/stream.ServiceCenterStream/Connect`，已走双向流的 SDK 不用改地址。
- **服务中心管理面**：hub0040 实例/令牌/运行时，hub0041 命名空间（管理仍要实例名），hub0042 服务列表按命名空间查询、批量删除、服务关系与节点列表，hub0043 配置走 v3 草稿/发布。集群事件在变更点发布，对端只改本机视图。
- **INTERNAL 发现按命名空间定位**：历史 `ServiceCenterMetadata` 往往没有 `instanceName` / `environment`。代理只读 `tenantId`、`namespaceId`、`groupName`、`serviceName`，用唯一命名空间反查中心。负载均衡仍用该服务已配置的策略。

### 变更
- **下线旧服务中心包**：删除 `internal/servicecenter` 与 `cmd/servicecenter-testd`。引导、控制台、集群同步和代理发现只走 v3。Unary `ServiceRegistry` 不再存在；原来的双向流客户端仍可注册。
- **临时节点与空目录**：INTERNAL 最后一个临时节点离开后删除空目录；NACOS/CONSUL 等外部类型空目录保留。控制台建的 0 节点定义仍出现在 hub0042。数据面注销只摘本连接节点，不驱逐对端集群实例。
- **中心未就绪才沿用上次健康名单**：`lastGood` 仅在中心未初始化、未运行或视图未追齐时用 45 秒内的名单。服务已不存在或健康列表为空直接失败，避免 INTERNAL 清理或 SDK 重启后打到死节点。

### 修复
- **心跳还在的节点不再被 Evictor 误摘**：扫描前再读 Cache / 活视图。库行心跳比驱逐快照新则不删 Redis、不广播、不告警。resident 等仍在跑的客户端不会再出现「已驱逐告警、列表里节点还在」。
- **集群驱逐先确认删库**：Owner 先按心跳条件删库，成功后再清活视图并广播。避免副本按空 Redis 把刚续上的节点摘掉。对端已认领或心跳更新的驱逐包会被丢掉。

### 优化
- **服务中心告警字段对齐**：统一带租户、实例、环境、时间。驱逐不足 5 个不再写「大量」；单节点补命名空间/分组/地址。健康检查详情改为中文；断连原因与订阅操作写成可读文案。开关仍读实例 `ExtProperty` 的 `alert*`（`Y`/`N`），总开关默认关。

## [3.3.7] - 2026-09-17

### 修复
- **日志刷盘失败不再整批丢掉**：数据库 / Mongo / ClickHouse 定时 Flush 或满批直写遇到超时、选主、网络等可重试错误时，把该批插回缓冲头部，下次 Flush 优先重试。文档过大、重复键等数据错误仍丢弃，避免同一坏文档死循环。回灌条数上限为 `max(队列容量, 4 倍批量)`，到顶丢掉较新未刷条目。失败后按刷新间隔冷却（最短 1s），冷却期内满批只入缓冲、不再热循环 Insert。`Close` 先置 `closed` 再排空 Flush，关停后不再回灌。转发路径与主表字段不变。

### 变更
- **访问日志入队满则立刻丢**：`SubmitWriteLog` 改为 `OfferWait(0)`，不再短等 20ms。响应已写出且耗时已封口，空等会拖住 HTTP/1.1 复用连接上的下一条。队列仍 65536，满了丢弃并计数；worker、`WriteLog`、静态跳过不变。后端追踪仍满则短等 20ms。
- **日志查询条件对齐字段**：筛选「最小耗时」改名为「总处理时间」，仍打 `totalProcessingTimeMs`。高级条件新增「网关节点IP」，库 / Mongo / ClickHouse 对 `gatewayNodeIp` 精确匹配；列表同步展示该列。

## [3.3.6] - 2026-09-11

### 修复
- **密文传输在 HTTP 下可登录**：局域网 IP / 纯 HTTP 没有 `crypto.subtle`，包装改为回退 RSA-OAEP-SHA256，不再在 `importKey` 处抛错。
- **登录不再区分账号是否存在**：`/user/login` 在用户不存在与密码错误时返回同一文案和 `ED00103`。登录日志仍分别记「用户不存在 / 密码错误」。不存在的账号也会走一遍口令校验耗时，避免按快慢枚举。
- **个人资料不可越权改他人**：用户设置改为 `/user/profile`，身份只取 session。不再走 `hub0002/editUser`。请求里的 `userId` 忽略；只更新姓名/邮箱/手机/头像/性别，不能改部门、状态和管理员标记。`editUser` 仍需 `hub0002:edit`，只给用户管理。
- **登录验证码一次性核销**：图形验证码 HMAC 票在首次校验后立即作废（对错均核销）。时效内重放同一 `captchaId` 返回过期。本节点内存记录；有 default 缓存时用 `SetNX` 跨节点共享（切 Redis 后全集群生效）。

### 变更
- **环境设置 Web 访问支持密文传输**：原「Web访问超时」改为「Web访问」。可开启前后端口令字段 RSA-OAEP 包装；密钥对写入 `HUB_SYS_SETTING`（`webTimeout` 分组），私钥 `ENCY_` 入库，全集群共用，不写 `web.yaml`。关闭开关保留钥、不再轮换。登录、改密、建用户在开启后拒绝明文。
- **后端追踪离开返回路径**：`WriteBackendTraceLogSync` 在代理 defer 里只抽 ID、响应大小和已传入的头/体，入独立提交队列；组对象、头 JSON、body 截断和写库在 worker 中做。队列满同样短等 20ms，计入同一实例 pending，关写入器时与访问日志一起排空。从表字段、重试次数与多服务分别记账不变。
- **日志批处理超时生效**：`batchTimeoutMs` 不再只保存。数据库 / Mongo / ClickHouse 写库与文件刷盘用该值作为 I/O 超时。新建/补空默认 30000ms（对齐原先写超时）；已落库的旧表单 1000ms 运行时抬到 30000，不改库行。大于 1000 的已保存值照用。刷新间隔仍走 `asyncFlushIntervalMs`。建表 DDL 不变。
- **单服务请求体按需缓冲**：`proxyRequest` 不再无条件 `ReadAll`。会重试或记请求体时仍整包缓冲，`request_body` 为完整转发体，截断只在写库；两都不开则原样流向上游。多服务、主表字段与控制台重发不变。
- **转发头只深拷一次**：单服务 defer 里上下文和后端追踪共用一份发出头；多服务仍每条上游各拷一份只当参数传入，不写共享 ctx。主表 Original* 与从表字段不变。

## [3.3.5] - 2026-09-11

### 变更
- **HTTP 代理连接池默认值**：`MaxIdleConns` 默认由 100 调整为 2048（每 host 空闲约 512、每 host 上限约 4096）。已落库的实例仍用原配置，需在控制台改保存后生效。转发、重试与日志逻辑不变。
- **访问日志固定 worker 提交**：`finishRequest` 不再每条请求 `go WriteLog`。快照后入 65536 有界队列，由 GOMAXPROCS 个 worker（4～32）调用原 `WriteLog`（主表字段、端口重放 UPDATE、静态跳过不变）。队列满先等 20ms，仍满才丢弃并计数，不长时间反压转发。`GetAccessLogSubmitStats` 可看积压与丢弃数。
- **日志写入器对齐**：Mongo / 数据库 / ClickHouse / 文件共用有界入队（满则短等再丢）、队列/批量/刷新间隔走同一套默认值辅助函数、Flush 先拷缓冲再解锁写、关停先排空再刷剩余批、写库/刷盘 30s 超时。ClickHouse 批量下限 5000 只作用于写入器，不改共享配置；主表也尊重是否批量。文件写入器异步时不再在提交 worker 上持锁写盘，从表不再双重换行。控制台仍满则立刻丢，避免堵住 stdout。重放 UPDATE、reset、主表字段不变。
- **日志配置默认值对齐**：新建实例、控制台表单、保存补空与 `SetDefaults` 统一为异步队列 10000、刷新间隔 5000ms、批超时 5000ms；表单队列下限 100（与校验一致）。已落库行与建表 DDL 不变。
- **关停/重载不再提前拆写入器**：`CloseLogWriter` 先等该实例提交队列写完再关。同 ID 热更新等旧 writer 在途 `Write` 结束再 Close。实例 ID 是主键，重载不能改号；写入器只在新建 `InitLogManager`、删除 `CloseLogWriter`。
- **访问/追踪日志耗时**：毫秒按四舍五入，不足 1ms 的真实间隔记 1，避免打印成 0。主表总时间仍是墙钟；重试 `time.After` 等待从 `gatewayProcessingTimeMs` 中扣除，不再算成网关计算时间。表结构与 reset/重发不变。

## [3.3.4] - 2026-09-02

### 变更
- **网关实例配置改走数据库**：删除易误导的 `configs/gateway.yaml`。`app.gateway.configSource` 默认 `database`，监听端口与路由在控制台「网关管理」维护。yaml/json 仅作兼容路径，缺文件不再挡住启动。
- **日志控制台与行模板**：文件输出保持原逻辑。`output: console` 额外写标准输出供采集；`output: stdout` 与原先一样不生效。`encoding` 只控制 `json` / `console` 行格式。`format` 每种变量一个：`${time}` `${level}` `${msg}` `${caller}` `${stack}` `${logger}`。
- **进程级健康检查写在控制面配置**：`web.health.path`（默认 `/health`）挂在 `web.port`，不读实例表。实例配置损坏时数据面可能没起来，本接口仍返回 `ok`。
- **数据面监听口内置探活**：默认 `/_gw/health`，避开业务 `/health`。空/`off` 关闭且不包处理器。仅精确 `GET/HEAD`，在进引擎前返回。实例配置坏了听不上时没有这条口，不阻塞进程启动。
- **访问日志增加控制台输出**：日志配置「输出目标」可选 `CONSOLE`，写入进程标准输出供采集。后端原已支持，控制台表单补上该选项。

### 修复
- **数据面配置异常不再拖垮进程**：实例表查询失败、单条配置损坏、端口占用或证书错误只跳过对应实例并记日志，控制面（12003）继续启动。
- **控制台访问日志有界队列**：`ConsoleWriter` 单消费者写 stdout，`Write` 只投递；队列满丢弃并计数，避免 stdout 堵塞把快照堆在请求 goroutine 里。

## [3.3.3] - 2026-09-02

### 修复
- **静态精确重写按字面字符串替换**：`exact` 不再要求整段查找路径等于 From。路径中出现该字符序列即替换（如 `A05SysBizWebVue` → `A05logWebVue` 作用于 `/A05SysBizWebVue/js/app.js`）。整段相等仍可用同一规则覆盖。

### 变更
- **MySQL 建表与连接不再写死 utf8mb4**：`scripts/db/mysql` 与启动脚本历史表去掉 `DEFAULT CHARSET=utf8mb4`，继承当前库字符集/排序规则。DSN 未配 `charset` 时不再默认 `utf8mb4`，跟库走。企业可用 `utf8` / `utf8_bin`；需要覆盖时再在 `database.yaml` 填写 `charset`。
- **Oracle 连接不再写死 AL32UTF8**：DSN 不再默认 `CHARSET=UTF8`、`NLS_CHARACTERSET=AL32UTF8`、`NLS_LANG=AMERICAN_AMERICA.UTF8`。未配置则跟库/客户端环境；需要覆盖时再填 `nls_lang` / `charset` / `nls_characterset`。
- **tenantId 统一 VARCHAR(32)**：`HUB_METRIC_SERVER_INFO`、`HUB_SERVICE_AUTH_TOKEN` 与 Oracle/SQL Server 对应建表改为 32，与全库主键宽度一致。`traceId` 仍为 64。已有库不追加 ALTER。
- **密码工具明文输入**：`password_plugin` 交互加密改为明文回显，加密结果同时打印原文；Windows 控制台可右键粘贴。不再使用无回显模式（该模式会挡住粘贴）。

## [3.3.2] - 2026-08-27

### 修复
- **网关实例导出导入丢失路由后端**：`exportGatewayInstance` / `importGatewayInstance` 补上路由 `backendType`、`redirectStatus`、`redirectLocation`，并同步 `HUB_GW_STATIC_HOST_CONFIG`。重定向路由与静态资源托管不再在导入后变成默认服务代理。

## [3.3.1] - 2026-08-27

### 新增
- **SQL Server 数据源**：`pkg/database` 按现有 dialect + sqlbase 路径接入 `sqlserver`（别名 `mssql`）。占位符 `?` 改写为 `@p1`，分页 `OFFSET/FETCH`，限删 `DELETE TOP (?)`。YAML 见 `sqlserver_main`。
- **SQL Server 脚本库**：`scripts/db/sqlserver/` 由 MySQL 脚本转换，启动初始化与 MySQL 一样扫描该目录（跳过 `init.sql`）。覆盖默认实例、命名实例（SQL Browser / 固定端口）、Azure SQL TLS、Always On 只读意图与多子网故障转移、Windows/NTLM 集成登录、镜像 Failover Partner；Azure AD / Always Encrypted / krb5 请直接填 `dsn`。

### 修复
- **SQL Server 列表为空**：`SELECT COUNT(*)` 在 SQL Server 没有列名，扫描对不上 `db:"COUNT(*)"`，总数被当成 0，有数据的列表（如用户）直接返回空。COUNT 现统一别名为 `cnt`，扫描同时认空列名 / `COUNT(*)` / `cnt`。
- **SQL Server 监控查不到最近数据**：`time.Time` 被编成 `datetimeoffset`，和 `DATETIME2` 比较时列被当成 UTC，东八区最近一小时对不上库里的本地时间。参数改为按墙钟绑定。
- **SQL Server 脚本**：转换器不再把字符串里的 `TEXT`/`JSON` 改坏；`VARCHAR` 对齐为 `NVARCHAR` 并使用 `N'...'`；补丁与种子数据改为 `IF NOT EXISTS`，已有中文名会 UPDATE 修复乱码。`ALTER ADD` 带 `COL_LENGTH` 判断。访问日志加长字段写进表脚本（不再只放在不执行的 `init.sql`）。
- **默认 SQLite 减少 table is locked**：文件库默认 `cache=private`（不再用已过时的 shared cache）。SQLite 分批删除改为先 CTE 物化 `rowid` 再删，避免同表嵌套 SELECT+DELETE。


## [3.3.0] - 2026-08-26

### 新增
- **全局环境变量（hub0009）**：环境设置新增「全局环境变量」。密文勾选后以 `ENCY_` 入库，列表不回显原文；编辑留空表示不改值。Header 过滤器的值、路径重写的查找/替换支持 `${NAME}` / `${NAME:默认值}`，转发时按租户展开，未配置且无默认值替换为空串。保存后本机立即生效，集群走既有 `ENV_SETTING/RELOAD`。网关接流量前会先灌入设置缓存，避免展开时变量仍为空。

### 修复
- **限流键不再常驻内存**：四种算法原先把计数存在进程内 `map`，只在同一 key 再次访问时才删除；随机 path/IP 会无限增长。现改为写入已注册的 `pkg/cache`（`custom_config.cache_name` 或 `default`），闲置键按 TTL 过期（最短 60 秒，并覆盖窗口与桶填满时间）。限流模块不再自行 `NewMemoryCache` / `AddCache`。缓存故障时仍放行，避免存储不可用变成全站 429。开启限流时须已有可用 cache（默认 `database.yaml` 的 `memory_cache` 即可，不必开 Redis）。
- **访问日志不再拖住 HTTP 对象**：`finishRequest` 快照后将 `Request`/`Writer` 置空，异步写日志不再拖住请求体缓冲。
- **健康检查超时不再丢弃进行中的探测**：改用 `NewRequestWithContext`，超时会取消 HTTP；`Stop` 时 `CloseIdleConnections`，避免空闲连接堆积。

### 变更
- **内存缓存默认容量**：`memory_cache.max_size` 与未写配置时的代码默认值由 10000 调整为 200000。`memory_temp` / `memory_session` 未改。


## [3.2.9] - 2026-08-23

### 修复
- **静态资源不再擅自 301**：未配置路由重定向时，静态托管不再给目录补尾斜杠。`sce-vcom-dialogs.sec.js` 这类地址不会再被改写成 `.js/` 后 404。目录请求直接出索引；带扩展名的 URL 落到目录时直接 404，不会把 index 当成脚本。
- **前缀匹配按路径段边界**：`/app` 只命中 `/app`、`/app/`、`/app/...`，不再误伤 `/application`、`/app.js`。`/app/*` 同样按段切；`/app*`（星号前无 `/`）仍按字面前缀。路径含 `/**` 的精确匹配按通配符处理子路径，兼容历史配置。
- **索引查找遵守符号链接策略**：目录索引改用 `Lstat`。未开跟随链接时，指向根外的目录链接回 403，不再经 `Stat` 读出站外 index。
- **检视错误不再当成缺失 404**：权限、符号链接、逃逸回 403；其它磁盘异常回 500，且不写入 5 秒缺失缓存。仅「文件不存在」才继续索引或 404。
- **静态响应记下真实状态码**：`ServeContent` 的 304 / 206 写入网关状态，访问日志不再一律记 200。成功命中（file/index/spa，含 304/206）仍不落库。

### 新增
- **静态托管可选目录补斜杠**：`redirectDirectorySlash` 默认关，打开后目录请求 301 到 `path/`（带扩展名的 URL 仍不补）。已有库由启动脚本对 `HUB_GW_STATIC_HOST_CONFIG.sql` 末尾 ALTER 增量补列，不必另跑 patch。
- **占位符精确匹配开关**：`rootTokenExact` 默认关（`d10app` 仍命中 `d10`）；打开后第一段必须整段相等。
- **OPTIONS 回 204**：静态路由不再对预检/探测回 405，便于已配 CORS 的跨域访问。
- **静态 ETag**：按修改时间与大小写出 `ETag`，支持 `If-None-Match`。
- **静态托管对齐常用 nginx 静态能力（分栏配置）**：备用目录（同一相对路径再找，最多 3 个）、按扩展名覆盖缓存、无预压缩时对文本现场 gzip、白名单页面安全头；HTML/文本自动 `charset=utf-8`。已有库由启动脚本对 `HUB_GW_STATIC_HOST_CONFIG.sql` 末尾 ALTER 增量补列。

### 变更
- **静态剥前缀与路由开关对齐**：路由 `stripPathPrefix` 为 Y 时，静态查找也会剥前缀。
- **静态结果码**：磁盘异常为 `error`（500）；可选目录 301 为 `redirect`；OPTIONS 为 `options`。路由后端「重定向」仍走 `proxy_type=redirect`。
- **Windows 连接点按链接处理**：未开跟随链接时与 symlink 一样拒绝。
- **缓存与 206 体积**：打开失败立刻踢掉缓存项；Range 响应按实际写出字节记账。
- **静态访问日志带最终路径**：异常访问日志备注增加 `static_path=`，为命中文件或最后一次查找的磁盘路径。

## [3.2.8] - 2026-08-21

### 变更
- **发版流水线 niuma-ui**：CI 钉到 npm `niuma-ui@1.1.7`（日期选择器年前后切换、输入框清除/密码按钮退出 Tab 序）。本地开发仍用 package.json 的 link。
- **登录响应不再返回 sessionId**：身份只走 HttpOnly Cookie `HUB_LG`。登录、`userinfo`、刷新会话的 JSON 不再带完整会话 ID。
- **租户管理员标记仅现任租户管理员可授**：`addUser` / `editUser` 忽略非管理员请求体中的 `tenantAdminFlag`；非管理员试图把 N 改成 Y 时 403。编辑时保留原值，避免表单默认 N 把管理员降权。
- **种子管理员首次登录须改密**：默认 `admin` / `123456` 仍可登录，但 `mustChangePwd=Y`，进系统前只能改密或登出。启动脚本按默认口令哈希增量 UPDATE，已改密的现网管理员不受影响。
- **改密特殊字符放宽、新建用户只校验长度**：改密仍要求大小写、数字和特殊字符，特殊字符改为任意标点或符号（不再限于 `@$!%*?&`）。新建用户初始口令只校验 8-20 位，首次登录再按完整策略改密。

### 修复
- **登录忘记密码 404**：无自助重置接口，改为说明页（联系管理员在用户管理中重置），并兼容旧路径 `/hub0001/forgot-password`。
- **顶栏用户菜单改为 Popover**：头像/姓名弹出卡片，主题切换放在弹层内，顶栏不再单独放主题按钮。

## [3.2.7] - 2026-08-21

### 新增
- **企业级改密与重置**：本人改密只认 session，服务端校验 8-20 位复杂度（大小写、数字、`@$!%*?&`），失败按账号冷却。管理员重置生成一次性临时密码、踢会话，并置 `mustChangePwd=Y`，登录后只允许改密/登出。新建用户同样须首次登录改密。已有库由启动脚本对 `HUB_USER.sql` 末尾 `ALTER` 增量执行补列，不必另跑 patch。

### 修复
- **归档分批删除**：生命周期清理用 `sqlutils.BuildLimitedDeleteQuery` 按批 DELETE（默认每批 2000，MySQL `LIMIT` / Oracle `ROWNUM`），不用主键 IN 列表；单轮有批次上限，剩余下轮再删。
- **集群 ACK 与事件天数对齐**：`HUB_CLUSTER_EVENT_ACK` 不再读 yaml `ack_retention_hours`，与环境设置「集群事件」保留天数相同。

### 变更
- **用户口令改为 bcrypt 哈希**：登录、建用户、改密统一走 `pkg/security.HashPassword` / `VerifyPassword`。兼容历史明文和 `ENCY_` 密文，登录成功后静默升级为当前成本哈希。查询接口不再回传密码。默认管理员种子改为 `123456` 的 bcrypt 哈希。数据库、Redis 等需还原的密钥仍用 `ENCY_` 可逆加密。
- **管理端 HTTP 超时与 axios 对齐**：`http.Server` 的 Read/Write 超时跟随环境设置 `requestTimeoutSeconds`，保存后同步；未落库时仍回落 `web.read_timeout`。

### 新增
- **OTLP 链路追踪**：进程启动时由 `cmd/init` 调用 `pkg/tracing.Open` 创建全局 Tracer（网关数据面、管理端与其它模块共用）。配置写在 `configs/app.yaml` 的 `app.tracing`。默认关闭；开启后识别/生成 W3C `traceparent` 并在转发上游时注入，内部 `trace_id` 仍写访问日志。配置了 Collector endpoint 时异步导出 OTLP。改配置需重启进程。说明见 [链路追踪](docs/zh-CN/10-链路追踪.md)。
- **环境设置与归档（hub0009）**：系统设置可配归档天数、归档任务与 Web 超时。审计、任务、预警、集群、指标由生命周期单节点清理；网关访问日志仍按实例保留。
- **归档任务（retentionJob）**：独立分组控制统一清理 Job 的启停、分钟级间隔与每天开始时刻。关闭启用后停止清理。填写开始时间则每个自然日该时刻执行一轮；留空则按间隔反复执行（最短 1 分钟，默认 60 分钟）。
- **环境设置集群同步**：保存 hub0009 分组后发布 `ENV_SETTING/RELOAD`，其它节点从库重载该分组（含 HTTP 超时）。发布节点已写入本机缓存，轮询会排除自身。集群未就绪时跳过发布。

## [3.2.6] - 2026-08-20

### 新增
- **Linux arm64 发布包**：CI 增加 `gateway-linux-arm64-{version}.tar.gz`（`ubuntu-24.04-arm` + manylinux2014 aarch64）。标准 Docker 在对应架构 runner 上原生构建，并推 `{version}-amd64` / `{version}-arm64`，再合成多架构 `{version}` / `latest`。Oracle 包、Oracle 镜像与 Windows 仍为 amd64（Instant Client 21.18 仅 x64）。
- **审计日志查看（hub0004）**：系统设置下查询 `HUB_AUTH_AUDIT_LOG`（操作人、动作、模块、目标、结果、时间范围），只读详情。已有库执行 `patch_auth_resource_20260820_hub0004.sql`（并确认已有审计表）。
- **审计日志加固**：业务失败与无权限拒绝记 `result=N`；未声明后缀的写按钮默认入账；登录成功与踢会话写入审计；登录失败仅在账号进入冷却时记一笔（验证码/单次密码错误走 `HUB_LOGIN_LOG`，避免刷爆）。导出按当前筛选条件用数据库游标逐行写出 CSV，不限制条数。已有库另执行 `patch_auth_resource_20260820_hub0004_export.sql`。写入失败日志关键字 `AUDIT_WRITE_FAILED`。

### 修复
- **标准 Docker arm64 镜像 CGO 编译失败**：`ARG TARGETARCH=amd64` 不会被 `--platform linux/arm64` 覆盖，ARM runner 上 Go 把 `-m64` 传给本机 gcc。改为无默认值的 `TARGETARCH`，`go build` 显式传 `GOARCH`，并校验与 `GOHOSTARCH` 一致。

### 变更
- **标准 Docker 运行时升级 Alpine 3.19 → 3.23**：构建阶段钉 `golang:1.24-alpine3.23`，与仍在支持期内的 Alpine 对齐。
- **登录页首包减负**：Vite 不再把 Monaco / CodeMirror / xterm 打进登录图；boot 预加载运行时单独成块。`@/ui` 不再 re-export 代码编辑器（改从 `@/ui/code-editor` 引入）。主布局按需加载。CI 钉到 npm `niuma-ui@1.1.6`（`sideEffects` 便于摇掉未使用的编辑器）。本地开发仍用 package.json 的 link。
- **审计与鉴权分离**：权限中间件只做校验。审计由 `ApplyGlobalMiddleware` 挂载的 `AuditMiddleware` 统一落库；业务模块 `SetEvent` 计入对象，登录 `WriteDirect`，踢会话当场写。未 SetEvent 的请求不记审计。网关实例/路由/代理、安全子配置、调度任务、服务中心、命名空间、配置中心、隧道、告警配置、网关日志重发与审计导出已按此写入。

## [3.2.5] - 2026-08-20

### 新增
- **管理端按钮级鉴权**：路由组先校验登录与 MODULE；写接口在路由上声明 `RequireButton`（服务端写死按钮码，不信任客户端 `buttonCode`）。查询/详情未声明按钮时有模块即放行。租户管理员跳过校验。目录里没有该 BUTTON 时拒绝，避免拼错码被当成未配置而放行。`hubplugin` HTTP 代发映射到 `hub0023`，需 `hub0023:reset` 或 `hub0023:batchReset`。
- **前端按资源码藏按钮**：侧栏 `hasModule`、路由守卫、工具栏/搜索 `{moduleId}:{key}`、表单写权限 `hasFormWritePermission`。子弹窗沿用入口码（如 `hub0021:corsConfig`），无子码时入口码即写权限。
- **权限变更即时失效**：改角色授权或用户角色后踢掉相关会话。角色授权时勾选按钮会带上父级，勾选 MODULE/GROUP 会带上子孙。
- **写操作审计**：`HUB_AUTH_AUDIT_LOG` 记录 CREATE/UPDATE/DELETE/ROLLBACK/GRANT。用户/角色/资源/安全配置/预警日志/HTTP 代发在成功后写目标 ID 与名称；其余声明了写按钮的接口由中间件兜底（含请求里的主键）。已有库需执行对应建表脚本。
- **权限目录补齐写按钮**：`hub0006` 补 add/edit/delete；新增 `hub0003` 定时任务 MODULE 及调度器/任务写按钮；补 `hub0020/21/22:securityConfig`、`hub0082:edit`。sqlite / mysql / oracle 三份 `HUB_AUTH_RESOURCE.sql` 同步。已有库执行 `patch_auth_resource_20260820.sql`（并确认已有 `HUB_AUTH_AUDIT_LOG`）。超级管理员初始化仍全量授予目录资源。
- **登录图形验证码防刷**：验证码改为 HMAC 签名票 + 服务端 PNG，答案不出网、不写缓存。登录强制校验验证码；凭据失败按账号渐进冷却（第 5 次 30 秒，第 6 次 1 分钟，之后 2 分钟），登录页显示剩余秒数。验证码填错不计入。

### 变更
- **登录权限不再自动展开**：角色只拿到直接授予的资源码，有 MODULE 不等于有该模块全部按钮。只读角色仍只授 GROUP/MODULE 与 view/search/reset 等查询类按钮。
- **鉴权直接查库**：多实例下缓存失效不一致，权限服务暂不走进程内缓存。
- **发版流水线 niuma-ui**：CI 从前端 link 替换为 npm `niuma-ui@1.1.5`（含 1.1.4 的 Select/Table/Terminal/Dialog 与 1.1.5 的命令式弹窗销毁修复）。本地开发仍用 package.json 的 link。

## [3.2.4] - 2026-08-16

### 新增
- **路由重定向后端**：路由后端可选「重定向」，同页填写 301/302/307/308 与 Location。命中后按 RFC 9110 写出跳转并终止链路：`Location`、非 HEAD 的短 HTML 链接正文；301/308 不强制禁缓存，302/307 带 `Cache-Control: no-store`。目标支持站点内绝对路径（`/#/datahublogin`）、http(s) 绝对地址，以及 `{scheme}`/`{host}`（scheme 优先 TLS，其次单一合法的 `X-Forwarded-Proto`；host 只认请求 Host）；拒绝协议相对地址、用户信息和换行。已有库需为 `HUB_GW_ROUTE_CONFIG` 增加 `redirectStatus`、`redirectLocation`。
### 修复
- **正则路由路径不再自动补 `/`**：匹配类型为正则时，路径按输入原样保存（如 `^/datahub01webVue/(d10|d12)`），不再默认加上前导斜杠。精确匹配与前缀匹配仍自动补 `/`。

## [3.2.3] - 2026-08-16

### 新增
- **路由静态资源托管**：路由后端可选服务代理或本机目录。命中后从本机目录出文件，不再转发上游。配置挂在 `HUB_GW_STATIC_HOST_CONFIG`，`HUB_GW_ROUTE_CONFIG.backendType` 区分 `proxy`/`static`（已有库需执行对应 ALTER）。支持剥离前缀、路径重写（prefix/exact/regex）、目录索引、SPA 回退、缓存分层、预压缩、扩展名白名单、文件大小上限、自定义 404/403。查找顺序为过滤器改写路径 → 剥前缀 → 重写规则 → 文件/索引/SPA；静态映射不改请求 URI。成功命中不写访问日志、4xx 不告警，仅异常落库、5xx 告警。管理端在路由编辑选「静态资源」后维护，纯静态路由不展示转发路径项。
- **静态根目录允许名单**：根目录可写 `{v1,v2}`，剥前缀后用第一段路径匹配名单并展开；展开不得跳出固定父目录。

## [3.2.2] - 2026-08-15

### 新增
- **节点熔断接入数据面**：`enableCircuitBreaker=Y` 时按上游实例统计失败/慢调用；开闸后负载均衡跳过该节点，不按整服务直接 503。状态经 `pkg/cache` 读写，默认进程内 memory。
- **熔断阈值使用配置表**：服务定义只保留启用开关；阈值在列表右键「熔断配置」中维护，写入 `HUB_GW_CIRCUIT_BREAKER_CONFIG`。无行时运行时回退默认值。
- **熔断与失败重试分层**：失败重试只换节点；熔断按每次尝试记到对应实例，二者互不替代。
- **熔断键只按上游实例**：固定 `cb_node:{serviceId}:{nodeId}`。调用方 IP 属于限流，不再提供 service/route/ip 等统计维度。
- **全部开闸回退健康列表**：由 `nodesEligibleForSelect` 实现，不会把整服务熔死。
- **熔断使用时间滑动窗口**：按 `windowSizeSeconds` 分桶统计，过期失败不再拖住开闸判断。
- **上游 5xx 计入节点熔断**：连接失败/超时与 5xx 摘除该实例；4xx 不摘除，也不因此改重试。
- **半开探测占坑**：`Check` 占用 `halfOpenMaxRequests` 名额，避免恢复期并发打满刚复活的节点。

### 修复
- **SSE/WebSocket 正常结束被标成处理异常**：流式诊断改为写入访问日志 `noteText`，不再占用 `errorMessage`；控制台处理状态只认 `errorCode`/`errorMessage`。
- **熔断默认值不一致**：工厂回退值与配置表/表单对齐（开闸 60s、半开 3 次、慢调用 60000ms/50%）。
- **慢调用默认过短**：默认阈值从 1 秒改为 60 秒，避免把正常的长处理接口当成故障摘除。
- **告警日志当天查不到已发送记录**：查询把本地「今天」转成 UTC，东八区 16:00 之后的记录会被滤掉；已改为按本地墙钟时间查询。

## [3.2.1] - 2026-08-15

### 修复
- **Linux 发布包 glibc 过新**：流水线不再在 Ubuntu 24.04 上直接 CGO 编译（会链到 `GLIBC_2.38` 等，CentOS 7 / RHEL 7 启动即失败）；改为在 `manylinux2014`（glibc 2.17）容器内打包。动态链接器报错发生在进程进入 `main` 之前，不会写入网关 `service.log`，只会出现在 systemd journal / `/var/log/messages`。
- **Linux 打包容器 SIGPIPE 退出 141**：`set -o pipefail` 下 `ldd --version | head` 读完即关管道，改为直接打印 `ldd --version`。

### 变更
- **Linux 发布包权限与属主**：归档固定 `root:root`（`--owner=0 --group=0 --numeric-owner`），目录 `0755`、普通文件 `0644`、二进制与 `*.sh` `0755`，与 Reproducible Builds / GoReleaser 惯例一致。

## [3.2.0] - 2026-08-14

### 修复
- **Windows 发版流水线 MinGW 安装失败**：`setup-mingw@v2` 在 Chocolatey mingw 16 上删除已不存在的 `libpthread.dll.a` 导致任务退出；改为 `egor-tensin/setup-mingw@v3`。
- **标准版 Docker 镜像 apk 参数无效**：`apk add` 不支持 `--timeout` / `--tries`（那是 apt 选项），GitHub Actions 构建直接失败；已去掉。CI 构建改用官方 Alpine/Debian 源，避免默认阿里云镜像在海外 runner 上不可达。
- **Oracle Docker 构建找不到 libaio1**：`golang:1.24` 基础镜像已切到 Debian Trixie，包名变为 `libaio1t64`；构建阶段固定为 `golang:1.24-bookworm`，与运行时 `debian:bookworm-slim` 对齐。
- **阿里云 ACR 拒绝 OCI provenance**：`build-push-action` 默认附带 `application/vnd.oci.empty.v1+json` 证明，个人版 ACR 不识别；流水线关闭 provenance/SBOM 后再推送。
- **本地 Docker 推送脚本去掉明文 ACR 口令**：`scripts/docker/push.sh` 改为读取 `ALIYUN_USERNAME` / `ALIYUN_PASSWORD`（及可选 `ALIYUN_REGISTRY` / `ALIYUN_NAMESPACE`），未设置则拒绝推送。
- **前端生产构建缺少 Tailwind v4**：`niuma-ui/styles.css` 的 `@import "tailwindcss"` 在 npm 安装（无本地 link）时无法解析；宿主增加 `tailwindcss` / `@tailwindcss/vite` 并接入 Vite 插件。
- **CI 打包后控制台图标全空**：钉到 `niuma-ui@1.1.3`（含 1.1.2 的 `RsIcon` 导入修复，以及抽屉拖拽缩放与贴边定位）。
- **服务中心双向流命名空间订阅无推送**：`StreamHandler.handleSubscribeNamespace` 此前只写入连接本地订阅列表，未注册到 `ServiceSubscriber`，客户端收不到变更。现与 `SubscribeServices` 对齐，接入 `SubscribeNamespace` 并转发 `SERVER_SERVICE_CHANGE`，断连时 `UnsubscribeNamespace` 清理。

### 变更
- **Docker 镜像标签**：`{version}` / `latest` 为标准版（Alpine，MySQL/SQLite）；Oracle 版为 `{version}-oracle`。不再使用 `{version}-standard`。流水线与 `scripts/docker/build.sh`、`push.sh` 一致。
- **发版流水线推送阿里云 ACR**：与 GHCR 同一构建打相同标签；凭据使用 Secrets `ALIYUN_USERNAME` / `ALIYUN_PASSWORD`，未配置则只推 GHCR。

### 新增
- **GitHub Actions 多平台发布包**：tag `v*` 或手动触发时并行打 Linux/Windows 二进制（MySQL/SQLite 与 Oracle 两套）及 standard/oracle Docker 镜像；打包逻辑在 `.github/` 内维护，推 GHCR 并挂到 GitHub Release。
- **服务中心 SQLite E2E 测试环境**：`internal/servicecenter/testutil` 用临时 SQLite 建表/种子并启动 gRPC 实例；`internal/servicecenter/e2e` 覆盖注册发现、命名空间推送、配置 Watch、注销；`cmd/servicecenter-testd` 供 Java SDK 拉起真实服务端。
- **服务中心 API 缺口 E2E**：`api_coverage_test.go` 覆盖 RegisterNode、UnregisterService（整服务/带 nodeId）、SubscribeServices、ListConfigs/GetConfigHistory/RollbackConfig/DeleteConfig；`stream_control_test.go` 覆盖 Stream `CLIENT_SUBSCRIBE_NAMESPACE` 与 `SERVER_ERROR`；`ConnectionManager.Close` 单元测试覆盖 `SERVER_CLOSE` 广播。
- **服务中心认证落地与 E2E**：Bearer 占位改为真实校验——不透明 API Token（`HUB_SERVICE_AUTH_TOKEN`）与 HS256 JWT（密钥/issuer 来自实例 `extProperty`）；`testutil` 支持 `EnableAuth` 种子用户/令牌；`auth_scenario_test.go` 覆盖无凭证/错凭证拒绝与 Basic、API Token、JWT 成功路径及 Stream 认证；`servicecenter-testd` 支持 `SC_E2E_ENABLE_AUTH`。
- **服务中心 TLS/mTLS E2E**：`testutil` 自动生成自签 CA/服务端/客户端证书（含 127.0.0.1 SAN）；`EnableTLS`/`EnableMTLS` 启动选项；修复 mTLS 下 `ClientCAs` 从 `certChainContent`（CA PEM 或路径）加载；`tls_scenario_test.go` 覆盖明文拒绝、TLS 成功、mTLS 无客户端证书拒绝与成功；`servicecenter-testd` 支持 `SC_E2E_ENABLE_TLS` / `SC_E2E_ENABLE_MTLS`。

### 优化
- **表单日期绑定 RFC3339**：`RsDatePicker` 支持 `valueFormat=iso`（展示仍为墙钟）；数据表单 date/datetime 默认 `iso`，提交仍兜底转 Go `time.Time`。

## [3.1.9] - 2026-07-15

### 新增
- **网关日志参数/报文体关键字查询**：日志查询支持按请求参数、报文体关键字子串检索（关系库 / ClickHouse / Mongo）。
- **网关代际热重载**：新连接立即使用新配置，旧连接按优雅关闭超时排空，避免重载中断在途请求。
- **网关容量保护**：接入最大 TCP 连接数和最大在途 HTTP 请求数限制；请求过载时返回包含 `trace_id` 的统一 503 响应。
- **统一流式代理**：SSE 与两类 WebSocket 入口统一使用请求取消、滚动读写超时和代际排空生命周期；WebSocket 会话使用串行写泵和幂等资源回收。

### 优化
- **请求耗时与配置界面**：统一请求起止时间和异常访问日志，补全容量及优雅排空配置；统一管理前端浮层层级，避免对话框内提示被遮挡。
- **流式配置语义**：补齐路由超时、重试、WebSocket 和路径重写映射；明确 SSE 单服务、`timeout=0` 及长连接占用 `MaxWorkers` 的配置约束。
- **SSE/WebSocket 访问与后端日志**：按日志配置采样请求/响应报文前缀；写入转发字节数、断开/关闭原因；WebSocket 补充后端握手追踪。
- **网关对外错误文案英文**：对访问端返回的 `error` 统一为英文短句；`AddError`/运维日志仍可使用中文便于排障。
- **实例状态说明与时间**：列表展示 `reserved1` 最近异常说明；启动/停止同步刷新 `editTime`，重载成功/失败也会更新实例表时间戳与状态说明。

### 修复
- **路由关联服务重新选择未回显勾选**：已选服务点击「重新选择」时，选择弹窗内不再丢失原勾选状态。
- **网关重载稳定性**：修复连接分发、实例池锁顺序和旧代际资源释放问题，并增加热重载压力及竞态测试。
- **HTTP 访问下日志重发弹窗报错**：`crypto.randomUUID` 在非安全上下文不可用，改为兼容回退，避免 Gateway 日志重发页初始化失败。

## [3.1.8] - 2026-06-25

### 新增
- **Bearer Token 认证**：网关新增 `bearer-token` 策略，校验 `Authorization: Bearer <token>` 与配置值是否一致；认证配置页支持选择「Bearer Token认证」并填写 `token`。

### 优化
- **API Key 认证配置精简**：对齐 `APIKeyConfig` 定义，仅保留 `param_name`、`in`、`key` 三个字段；移除 `APIKeyItem`、多 Key 列表与前缀匹配；前端改为参数名 + 单个密钥值配置。
- **认证配置页**：按认证类型维护字段白名单，切换类型时清理无关参数；JWT 按算法显示 `secret`/`publicKey`；API Key / Bearer Token / Basic 独立配置区与提交校验。

### 修复
- **JWT 认证未真正验签**：接入 `golang-jwt` 实现签名、过期与可选 issuer 校验（HS/RS 系列算法）。
- **Basic 认证未生效**：修复 `BasicAuthFromConfig` 误返回 `BaseAuthenticator` 导致认证被绕过的问题；凭据改为恒定时间比较。
- **OAuth2 认证误放行**：修复工厂返回基础认证器导致静默通过；远端 Token 内省暂未实现时明确拒绝请求。
- **API Key 空密钥绕过**：未配置有效 Key 时不再放行；仅填参数名无法通过认证。

## [3.1.7] - 2026-06-18

### 新增
- **构建脚本支持直接打包**：构建后生成发布压缩包（Linux `tar.gz` / Windows `zip`），版本号改为 `--version` 指定。

### 优化
- **Oracle 客户端库不随包分发**：因 OTN 许可限制，打包不再包含 Oracle 客户端运行库，需在目标机器自行安装。

### 修复
- **服务节点地址编辑丢参**：编辑/保存时保留用户填写的完整 URL（路径与查询参数）。
- **网关转发参数覆盖**：转发时节点地址中配置的参数覆盖前台携带的同名参数。
- **服务定义改为静态配置不生效**：修复由"服务发现"改为"静态配置"（serviceType=0 零值被跳过）无法保存的问题。
- **服务发现改为静态配置残留元数据**：由"服务发现"改为"静态配置"时一并清空 `serviceMetadata`/`discoveryType`/`discoveryConfig`（字符串零值会被 skipZero 跳过），避免网关仍按服务发现路由。

## [3.1.6] - 2026-05-14

### 修复（Web 控制台）

- **主布局页签菜单切换后之前的状态丢失修复**：

## [3.1.5] - 2026-04-23

### 优化
- **弱网首屏**：静态 Loading + `boot.ts` 延后加载 `main.ts`，减少空白等待。

## [3.1.4] - 2026-04-21

### 新增
- **帮助手册使用说明**：基于 VitePress 的模块文档（与菜单分组对齐）；生产打包写入 `web/frontend/dist/docs/` 并由网关静态挂载至与控制台同源的 `/docs` 路径；头部帮助入口侧栏预览与「新窗口打开」优化。

### 修复
- **网关日志详情查看**：修复详情查看失败问题。

## [3.1.3] - 2026-04-11

### 新增
- **网关日志请求重发**：在网关日志查询中支持选中条目打开重发弹窗

### 修复
- **全屏缩放**：

## [3.1.2] - 2026-04-02

### 新增
- **服务发现路径负载均衡**：从服务中心（INTERNAL）拉取多实例时，与静态节点一致，按服务定义中的负载均衡策略（轮询、随机、IP 哈希、最少连接、加权轮询、一致性哈希等）选择目标实例；不再固定使用首个健康实例。

### 修复
- **网关日志「仅错误」查询**：修正仅查询错误日志时的条件与前后端参数语义（如 `errorOnly` 与网关状态码筛选），避免误查或漏查。
- **指标采集 server_info 生命周期**：停止指标采集时按当前 `metricServerId` 物理删除本机服务器信息行，避免容器等环境反复重启导致表中记录无限增长

## [3.1.1] - 2026-03-24

### 修复
- **Oracle 部分模块 SQL 语法兼容问题**：修复多处使用 MySQL 专有 `LIMIT` 语法的查询，在 Oracle 环境下报 `SQL command not properly ended` 的错误

## [3.1.0] - 2026-03-21

### 新增
- **主布局多页签**：已移除全局面包屑状态与路由守卫中的面包屑写入。
- **网关实例导出/导入（Excel）**：按 `gatewayInstanceId` 导出多 Sheet 配置并支持导入 Upsert。

### 优化
- **容器内应用目录**：由 `/opt/gateway` 改为 `/home/gateway`（与运行用户主目录一致，减轻部分环境挂载 `/opt` 的权限问题）；Oracle 版仍使用 `/opt/oracle`；`docker-compose` / K8s 示例与文档已同步，升级需将卷挂载目标改为新路径。
- **路由多服务名称显示**：选择服务时将服务名称映射（`serviceNameMap`）存入 `routeMetadata`，列表展示时优先显示服务名称而非 ID，解决多服务场景下仅显示 ID 的问题。

### 修复
- 新增用户时密码框误隐藏：改为按弹窗模式（新增/编辑）控制密码框显示，避免先填用户ID导致密码框消失。
- Docker 国内镜像与构建失败：Oracle 版默认阿里云 Debian 源，标准版默认国内 Alpine 源；build.sh 支持 -m/DEBIAN_MIRROR；修复镜像源替换 RUN 退出码导致构建失败。

## [3.0.9] - 2026-03-09

### 新增
- 🗄️ **Oracle 数据库支持完善**
  - Linux 安装脚本（`install-service-linux.sh`）增强 Oracle 环境变量检查
  - 安装时自动加载 `/etc/profile`、`~/.bash_profile`、`~/.profile` 以继承 `ORACLE_HOME`、`LD_LIBRARY_PATH`
  - 支持 `ORACLE_HOME` 下库文件在根目录或 `lib` 子目录两种解压结构
  - 当环境变量存在但 glob 检测失败时，直接使用 `ORACLE_HOME` 作为回退

### 修复
- 🐛 **修复 Oracle 表名超出 30 字符限制导致 ORA-00972 错误**
  - `HUB_STATEMENT_EXECUTION_HISTORY` 改为 `HUB_STMT_EXECUTION_HIST`（Oracle）
  - `HUB_SCRIPT_EXECUTION_HISTORY` 改为 `HUB_SCRIPT_EXEC_HIST`（Oracle）
  - MySQL、SQLite、ClickHouse 保持原表名不变

## [3.0.8] - 2026-02-28

### 新增
- 🚀 **网关日志自动清理功能**
  - 新增 `LogCleaner` 组件，支持自动清理过期的访问日志和后端追踪日志

### 修复
- 🐛 **[严重] 修复日志批量写入失败导致的死循环问题**
  - 修复 `Flush` 方法在批量写入失败后不清空缓冲区，导致每次定时刷新都重复尝试写入相同的失败数据
- 🐛 **修复日志写入时 HTTP 方法和路径过长导致数据库插入失败问题**

## [3.0.7] - 2026-02-19

### 新增
- 🚀 **服务注册发现集群支持（基于 Redis）**
  - 新增 `RedisServiceCache` 实现，支持服务注册中心集群部署

- 🔔 **服务注册中心告警支持**
  - 前端新增告警配置选项卡，支持 9 种告警场景配置
  - 后端集成启动/停止、节点注册/注销/驱逐、缓存同步、配置变更、连接断开等告警
  - 新增 `ConfigProvider` 接口统一配置访问

- 🔒 **Redis 配置支持加密密码**
  - Redis 配置的密码字段支持使用 `password_plugin` 加密

- 🔒 **数据库配置支持加密密码**
  - 数据库连接配置的密码字段支持使用 `password_plugin` 加密

### 修复
- 🐛 **[严重] 修复 Redis 缓存潜在的 Panic 和并发安全问题**
  - 修复 `getUniversalClient()` 返回 nil 导致所有 Redis 操作 panic 的问题
  - 修复 `Close()` 后继续使用导致 panic 的问题
  - 完整实现 TLS CA 证书加载功能
  - 将 `redis.go`（1338行）拆分为 8 个模块化文件，提高可维护性

- 🐛 **修复 Docker 容器中文乱码和日志识别问题**
  - 在 Alpine 镜像（Dockerfile）中添加 `musl-locales` 和 `musl-locales-lang` 包支持
  - 在 Debian 镜像（Dockerfile.oracle）中添加 `locales` 包并生成 `zh_CN.UTF-8` locale

- 🐛 **修复集群服务重启后回溯处理历史事件问题**
  - 修复集群服务重启时 `lastEventTime` 初始化为1小时前导致的问题

## [3.0.6] - 2026-01-30

### 新增
- 🚀 **服务注册发现功能增强**
  - 基于 gRPC 双向流的高性能服务注册与发现
  - 支持服务节点自动注册、注销与心跳检测
  - 支持服务订阅与实时变更推送（SubscribeServices、SubscribeNamespace）
  - 服务健康检查与自动故障剔除
  - 支持临时实例与永久实例
  - 支持服务元数据与标签管理
  - 多命名空间与分组隔离

- 🚀 **配置中心管理功能**
  - 支持配置的创建、修改、删除与查询
  - 支持配置变更实时推送
  - 支持配置版本管理与历史记录
  - 支持配置导入导出

## [3.0.5] - 2026-01-22

### 新增
- 🚀 **网关预警功能**
  - 新增网关日志告警功能，支持基于日志写入路径的自动告警
  - 支持状态码告警：可配置多个HTTP状态码（默认502），当请求返回指定状态码时自动触发告警
  - 支持超时告警：可配置超时阈值（默认120秒），当请求总耗时超过阈值时自动触发告警

- 🚀 **密码加密工具**
  - 新增独立的密码加密命令行工具（`password_plugin`），支持交互式和命令行参数两种模式
  - 支持 AES-256-CBC 加密算法，系统自动识别并处理已加密的密码字符串
  - 支持使用默认密钥（从配置文件 `app.encryption_key` 或环境变量 `GATEWAY_APP_ENCRYPTION_KEY` 读取）

## [3.0.4] - 2026-01-15

### 新增
- 🚀 **集群部署节点自动通知功能**
  - 新增集群事件发布/订阅机制，支持多节点自动同步
  - 网关实例启动、停止、重载配置时自动通知所有集群节点

- 🚀 **后端代理重试机制**
  - 新增 HTTP 代理请求重试功能，避免集群环境后端某个节点突然挂掉发现不及时
  - 支持配置重试次数（`RetryCount`）和重试超时时间（`RetryTimeout`），默认重试次数为 0（不重试）
  - 每次重试自动重新选择节点，避免一直重试同一台异常节点，提高请求成功率
  - 重试场景下累加所有重试的耗时，准确记录后端服务总耗时
  - 每次后端调用（包括重试）都会记录后端追踪日志，日志中包含重试次数信息
  - 支持单服务和多服务转发场景的重试机制
  - 使用原子操作保证多服务并发转发场景下的线程安全

### 变更
- ⚡ **集群功能数据库要求**
  - 集群功能依赖数据库作为事件存储和同步介质
  - **要求使用物理数据库**（MySQL、Oracle、PostgreSQL、SQL Server 等）

## [3.0.3] - 2026-01-12

### 变更
- 🔧 **配置工具包迁移**
  - 将 `cmd/common/utils/config.go` 迁移至 `pkg/config/path.go`
  - 统一配置路径管理，包括 `GetConfigDir()`、`GetConfigPath()`、`ResolvePath()` 等函数
  - 新增 `GetDuration()` 函数，支持时间间隔配置读取
  - 更新所有相关模块的导入路径

- 🔧 **构建脚本优化**
  - 修改 `build-win10.cmd` 启用 CGO 以支持 SQLite 数据库
  - 添加 GCC 环境检查，构建前提示安装 MinGW/TDM-GCC

- ⚡ **网关日志 IP 查询支持模糊匹配**
  - 关系数据库、MongoDB、ClickHouse 三种存储的日志查询均支持客户端 IP 模糊查询
  - 支持输入部分 IP 进行模糊搜索，如输入 `192.168` 可匹配 `192.168.1.1`、`192.168.0.100` 等

- 🔧 **网关日志和监控查询时间范围必填**
  - 网关日志查询和监控查询的时间范围字段标记为必填，显示红色星号提示

### 修复
- 🐛 **修复前端组件 HTML id 包含特殊字符问题**
  - 修复 Vue 组件中 HTML id 属性包含冒号（:）等特殊字符导致的问题

- 🐛 **修复日志记录客户端 IP 带端口号问题**

- 🐛 **修复右键菜单二级菜单被遮挡问题**

## [3.0.2] - 2026-01-07

### 新增
- 🚀 **路由包问题断言功能**
  - 新增请求体内容断言器（BodyContentAsserter），支持对 HTTP 请求体进行断言
  - 支持多种比较操作符：等于、不等于、包含、不包含、以...开头、以...结尾、正则匹配、存在、不存在
  - 支持大小写敏感/不敏感的比较选项
  - 优先使用上下文中已缓存的请求体，避免重复读取，提升性能
  - 正确处理请求体资源管理，确保无资源泄露

- 🚀 **Web 应用 HTTPS 支持**
  - 新增 Web 应用的 HTTPS 协议支持

### 修复
- 🐛 **修复断言比较操作符逻辑错误**
  - 修复 `Contains` 和 `NotContains` 操作符的参数顺序错误
  - 修复前：检查期望值是否包含实际值（逻辑错误）
  - 修复后：检查实际值是否包含期望值（逻辑正确）
  - 确保所有断言器（Header、QueryParam、Cookie、BodyContent 等）的比较逻辑一致

- 🐛 **修复多服务转发响应体乱码问题**
  - 修复多服务转发场景下，其中一个服务的响应体出现乱码的问题
  - 正确处理 Go `http.Client` 自动解压后的响应体，移除 `Content-Encoding` 头避免客户端二次解压
  - 确保日志记录中的响应体内容正确显示

- 🐛 **优化日志配置获取性能**
  - 在请求上下文中直接存储日志配置，避免重复获取
  - 根据日志配置（`RecordRequestBody`、`RecordResponseBody`）控制是否缓存和记录请求体/响应体
  - 仅在需要记录时才缓存请求体和响应体，减少内存占用
  - 使用 `MaxBodySizeBytes` 限制记录的大小，避免记录过大的内容

- 🐛 **修复网关功能权限初始化缺失问题**
  - 完善 hub0020、hub0021、hub0022 等模块的权限资源初始化脚本
  - 补充全局配置、路由过滤器、节点管理等子功能的增删改查重置子权限
  - 确保前端模块 `moduleId` 与数据库中权限资源一一对应，避免权限校验异常

- 🐛 **修复日志写入到操作系统日志问题**
  - 修复通过 systemd 启动服务时，应用日志和 GIN 访问日志被重定向到 `/var/log/messages` 的问题
  - 将应用日志默认输出从 `stdout` 改为文件 `./logs/gateway.log`，支持日志轮转
  - 将 GIN 框架访问日志输出到文件 `./logs/web.log`，避免输出到 stdout
  - 确保所有日志独立存储，不再混入系统日志，便于日志管理和排查

- 🐛 **修复分辨率导致页面布局显示问题**
  - 修复不同分辨率下页面布局显示异常的问题
  - 优化响应式布局，确保在不同屏幕分辨率下页面元素正确显示
  - 修复高分辨率或低分辨率显示器上的布局错乱问题

- 🐛 **修复 1024 以下端口绑定权限问题**
  - 修复 Linux systemd 服务无法绑定特权端口（如 443）的问题
  - 在 systemd 服务文件中添加 `AmbientCapabilities=CAP_NET_BIND_SERVICE` 和 `CapabilityBoundingSet=CAP_NET_BIND_SERVICE`
  - 在 Docker Compose 配置中添加 `cap_add: [NET_BIND_SERVICE]` 支持
  - 在 Kubernetes Deployment 配置中添加 `NET_BIND_SERVICE` capability
  - 改进网关启动代码的端口绑定错误检测，当绑定特权端口失败时提供明确的错误提示和解决方案
  - 支持非 root 用户绑定特权端口，提升安全性

## [3.0.1] - 2026-01-05

### 新增
- 🚀 **前端样式统一**
  - 统一前端 UI 组件样式规范
  - 优化用户体验一致性
  - 路由名称和网关日志中的路由名称使用主题主色突出显示

- 🚀 **网关后端服务群发功能**
  - 支持向多个网关后端服务批量发送消息

- 🚀 **权限资源管理**
  - 完善权限资源管理功能
  - 优化权限资源结构

### 变更
- ⚡ **网络隧道 SSE 传输优化**
  - 使用 `io.CopyBuffer` 替代 `io.Copy`，避免 Linux `splice` 系统调用导致的连接超时问题

- 🔧 **网关安全设置支持列表配置**
  - 网关安全设置部分支持列表配置方式
  - 提升配置灵活性和可维护性

- 🔧 **构建脚本优化**
  - 统一 Windows 和 Linux 构建脚本的打包路径和目录结构
  - 修复构建标签使用问题（Oracle 支持使用 `!no_oracle` 标签，而非 `ora` 标签）
  - 增强 Oracle 环境检查，环境不完整时停止构建并提示
  - 优化可执行文件与目录冲突处理逻辑
  - 修复 Windows 构建脚本中的链接器参数问题

### 修复
- 🐛 **修复 WebSocket 连接 hijack 后的响应处理问题**
  - 修复 WebSocket 升级成功后连接被 hijack 时，后续错误处理尝试写入 HTTP 响应导致的错误

- 🐛 **修复高并发场景下数据连接建立超时问题**
  - 修复客户端频繁出现 `dial tcp ... i/o timeout` 错误的问题
  - 添加重试机制，提高临时网络问题下的连接成功率

- 🐛 **修复隧道客户端服务注册后代理未启动问题**
  - 修复服务注册成功后未调用 `StartProxy` 导致 "proxy for service not found" 错误的问题
  - 确保服务注册成功后自动启动代理，服务注销时自动停止代理

## [2.0.4] - 2025-11-28

### 修复
- 🐛 **修复指标采集服务器信息管理器初始化问题**
  - 修复服务器信息插入时的唯一约束冲突问题
  - 优化查询逻辑，优先使用唯一约束字段（tenantId, metricServerId）查询
  - 确保服务器信息存在时执行更新而非插入操作

- 🐛 **修复限流器IP策略的IP提取问题**
  - 修复 ExtractIPKey 函数从 RemoteAddr 提取IP时未去除端口号的问题
  - 正确处理 X-Forwarded-For 头部包含多个IP的情况（取第一个）
  - 使用 net.SplitHostPort 正确分离IP和端口号

- 🐛 **修复语句执行历史记录ID生成可能重复的问题**
  - 修复 generateStatementId 和 generateExecutionId 函数使用时间戳可能生成重复ID的问题
  - 改用 random.Generate32BitRandomString() 生成唯一ID，确保分布式环境下也不重复
  - 使用时间戳+进程标识+原子计数器+强随机数组合，避免唯一约束冲突

## [2.0.3] - 2025-11-20

### 修复
- 🐛 **[关键] 修复异步日志记录的并发安全问题**
  - 修复日志记录时的竞态条件
  - 增强并发安全性保护

- 🐛 **[关键] 修复隧道客户端自动重连机制**

- 🐛 **内网穿透隧道功能超时问题修复**
  - 修复网络延迟较高情况下客户端数据连接建立超时问题
  - 修复带宽较低情况下连接超时问题

- 🐛 **修复 TLS 端口绑定异常问题**

### 变更
- ⚡ **隧道重连机制性能优化**
## [2.0.2] - 2025-11-11

### 新增
- 🚀 **内网穿透（隧道）功能**
  - 基于 FRP 架构的企业级内网穿透解决方案
  - 支持 TCP、UDP、HTTP、HTTPS 等多种协议代理
  - 反向代理：将内网服务暴露到公网
  - 客户端-服务器架构，支持多客户端连接
  - 动态服务注册与端口分配
  - 静态端口映射与负载均衡
  - 连接池技术，显著提升性能
  - 双向数据连接池（客户端到本地服务、客户端到服务器）
  - 池化连接预建立机制，降低连接延迟
  - 连接有效性检查，自动清理失效连接
  - 支持长连接（SSH、数据库等）与短连接（HTTP）
  - TCP 半关闭机制，优雅处理连接终止
  - 服务注册持久化，应用重启自动恢复

- 📊 **隧道管理界面**
  - 隧道服务器管理（hub0060）
  - 服务器节点管理（hub0061）
  - 隧道客户端管理（hub0062）
  - 隧道服务管理（hub0063）

### 变更
- ⚡ **性能提升**
  - 双重连接池机制，大幅降低连接建立开销
  - 连接复用率提升 80%+
  - 高并发场景下性能提升 3-5 倍
  - 减少 TCP TIME_WAIT 状态堆积
  - 优化内存使用，避免连接泄漏

### 修复

## [2.0.1] - 2025-10-24

### 新增
- 🚀 **服务注册中心功能**
  - 支持内部服务注册与服务发现机制
  - 支持 Nacos、Consul、Eureka、ETCD、ZooKeeper 等外部注册中心代理模式
  - 服务分组与授权管理
  - 服务实例自动注册、注销与心跳检测
  - 服务事件日志记录与追踪
  - 完整的服务健康检查机制
  - 支持临时实例与永久实例

- 🚀 **JVM 监控系统**
  - JVM 资源全方位监控（内存、线程、GC、类加载）
  - 堆内存与非堆内存详细监控
  - 内存池监控（Eden、Survivor、Old Gen、Metaspace 等）
  - GC 快照采集（jstat -gc 风格）
  - 线程监控与线程状态分布统计
  - 死锁检测与告警
  - 类加载器统计与性能分析
  - 应用级监控数据采集（线程池、连接池、自定义指标等）
  - 健康状态评级与智能告警

- 📊 **数据库支持增强**
  - 新增服务注册中心数据库表（4 张表）
  - 新增 JVM 监控系统数据库表（9 张表）
  - 完善 MySQL、Oracle、SQLite 初始化脚本
  - 优化索引策略

### 修复
- 🐛 修复服务以 service 方式启动时日志文件不滚动的问题

## [2.0.0] - 2025-08-05

### 新增
- **核心网关功能**
  - 支持基于路径、方法、Header 的智能路由
  - 轮询、加权轮询、最少连接等多种负载均衡算法
  - 服务发现与健康检查
  - 高性能 HTTP/HTTPS 代理转发

- **安全特性**
  - JWT、OAuth2、API Key 认证
  - IP 白名单/黑名单、User-Agent 过滤
  - 完善的 CORS 支持
  - 自动注入安全响应头

- **性能优化**
  - 令牌桶、滑动窗口限流
  - 熔断器，自动故障检测与降级
  - 支持 Redis 与内存缓存
  - 连接池高效复用

- **监控与运维**
  - 实时系统指标与 API 调用统计
  - 多格式结构化日志
  - 服务健康监控
  - 集成 pprof 性能分析

- **管理界面**
  - 直观的 Web 管理控制台
  - 可视化配置管理与实时更新
  - 实时性能与流量监控面板
  - 在线日志查看与检索

- **数据库支持**
  - MySQL 8.0+ 支持
  - MongoDB 4.4+ 支持
  - ClickHouse 分析型数据库支持
  - Oracle 数据库支持
  - SQLite 轻量级部署支持
  - Redis 缓存集成

- **其他特性**
  - 多租户架构支持
  - 配置热加载，无需重启服务
  - 优雅的关闭与重启
  - SFTP、SSH 工具集成
  - 定时任务与 Cron 管理
  - 指标采集与系统监控
  - 插件架构，便于扩展

### 技术细节
- 基于 Go 1.24+ 开发
- 使用 Gin 框架处理 HTTP
- 实现现代微服务架构模式
- 云原生设计，支持 Kubernetes
- 完善的测试覆盖
- 支持 Docker 容器化部署

### 配置
- 基于 YAML 的配置系统
- 支持环境变量
- 配置校验与热加载
- 提供丰富的示例与模板

### 性能
- 支持 10,000+ 并发连接
- 支持 50,000+ QPS
- P99 延迟低于 1ms
- 内存占用低于 100MB
- 空闲时 CPU 占用低于 5%

## [1.x.x] - 历史版本

### 说明
1.x.x 版本为内部发布版本，未在本日志中详细记录。
2.0.0 为首个公开发布版本，包含完整文档与 Apache 2.0 协议。

## 版本对比

| 版本    | 发布时间    | 主要特性                                       |
|---------|-------------|------------------------------------------------|
| 3.0.6   | 2026-01-28  | 服务注册发现增强、配置中心管理、节点重连复用修复 |
| 3.0.5   | 2026-01-22  | 网关预警功能、告警管理模块、密码加密工具、数据库初始化脚本完善 |
| 3.0.4   | 2026-01-15  | 集群部署节点自动通知、后端代理重试机制、事件发布/订阅机制        |
| 3.0.3   | 2026-01-12  | 配置工具包迁移、构建脚本优化、日志IP模糊查询、前端修复 |
| 3.0.2   | 2026-01-07  | 路由断言功能、断言逻辑修复、多服务转发乱码修复、日志优化、权限初始化修复 |
| 3.0.1   | 2026-01-05  | 前端UI统一、权限资源结构优化、隧道客户端修复、构建脚本优化 |
| 2.0.4   | 2025-11-28  | 指标采集初始化修复、限流器IP提取修复           |
| 2.0.3   | 2025-11-20  | 自动重连修复、心跳机制增强、服务注册重试       |
| 2.0.2   | 2025-11-11  | 内网穿透、双向连接池、死锁修复、性能优化       |
| 2.0.1   | 2025-10-24  | 服务注册中心、JVM 监控、日志滚动修复           |
| 2.0.0   | 2025-08-05  | 全面重构，Apache 2.0，完整文档                 |
| 1.x.x   | 内部版本    | 旧版内部版本                                   |

## 升级指南

### 从 2.0.x 升级到 3.0.1

本次升级包含网关安全管理配置的不兼容变更，需要重新配置安全设置：

1. **网关安全设置配置变更**
   - 安全设置部分支持列表配置方式
   - 原有安全设置配置格式已变更
   - **重要**：需要重新配置网关的安全设置（IP 白名单/黑名单、User-Agent 过滤、CORS 等）

**迁移步骤：**
1. 备份现有配置与数据
2. 备份当前网关安全设置配置
3. 使用安装脚本重新安装服务
   - **Linux**: 执行 `scripts/deploy/install-service-linux.sh` 重新安装服务
   - **Windows**: 执行 `scripts/deploy/install-service.cmd` 重新安装服务
4. 重新配置网关安全设置（IP 白名单/黑名单、认证策略等）
5. 在开发环境测试新配置
6. 验证安全策略是否正常工作
7. 采用滚动升级策略部署到生产环境

**注意事项：**
- 升级前请务必备份安全设置配置
- 升级后需要手动重新配置所有安全设置
- 建议在升级前记录当前的安全策略，以便迁移时参考

### 从 1.x.x 升级到 2.0.0
本次为重大版本升级，存在不兼容变更：

1. **配置格式**：YAML 配置全新设计
2. **API 变更**：采用全新 RESTful API 结构
3. **数据库结构**：表结构与命名规范更新
4. **依赖升级**：升级至 Go 1.24+ 及现代依赖

**迁移步骤：**
1. 备份现有配置与数据
2. 参考 `/configs/gateway.yaml` 新配置格式
3. 使用迁移脚本更新数据库结构
4. 在开发环境测试新配置
5. 采用滚动升级策略部署到生产环境

### 版本兼容性承诺
自 2.0.0 起：
- **遵循语义化版本规范**
  - 主版本号 (X.0.0)：不兼容的 API 变更
  - 次版本号 (X.Y.0)：向下兼容的功能新增
  - 修订号 (X.Y.Z)：向下兼容的问题修复
- 次版本和修订版完全向后兼容，无需升级指南
- 重大变更将在主版本中进行，并提前公告

**注意：** 3.0.1 版本虽然为修订版本，但包含网关安全管理配置的不兼容变更，需要重新设置。这是由于权限系统优化的必要性，我们将在后续版本中保持更好的向后兼容性。

## 贡献日志说明

贡献代码时请：

1. 将变更添加到 `[Unreleased]` 部分
2. 使用如下分类：
   - `新增`：新特性
   - `变更`：已有功能变更
   - `弃用`：即将移除的功能
   - `移除`：已移除的功能
   - `修复`：Bug 修复
   - `安全`：安全漏洞修复

3. 格式示例：
   ```markdown
   - **类别**：简要描述 [#PR编号](PR链接)
   ```

4. 链接相关的 Pull Request 和 Issue

## 支持与反馈

如需了解特定版本详情或升级支持：
- 查阅[项目文档](docs/)
- 提交 [Issue](https://github.com/fluxsce/gateway/issues)
- 参与[社区讨论](https://github.com/fluxsce/gateway/discussions)

---

**图例：**
- 🚀 新特性
- 🔧 改进
- 🐛 修复

- ⚡ 性能
- 🛡️ 安全 