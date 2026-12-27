# MinDoc 简介

[![Build Status](https://travis-ci.com/mindoc-org/mindoc.svg?branch=master)](https://travis-ci.com/mindoc-org/mindoc)
[![Build status](https://ci.appveyor.com/api/projects/status/7680ia6mu29m12wx?svg=true)](https://ci.appveyor.com/project/mindoc-org/mindoc)

MinDoc 是一款针对IT团队开发的简单好用的文档管理系统。

MinDoc 的前身是 [SmartWiki](https://github.com/lifei6671/SmartWiki) 文档系统。SmartWiki 是基于 PHP 框架 laravel 开发的一款文档管理系统。因 PHP 的部署对普通用户来说太复杂，所以改用 Golang 开发。可以方便用户部署和实用。

开发缘起是公司IT部门需要一款简单实用的项目接口文档管理和分享的系统。其功能和界面源于 kancloud 。

可以用来储存日常接口文档，数据库字典，手册说明等文档。内置项目管理，用户管理，权限管理等功能，能够满足大部分中小团队的文档管理需求。

##### 演示站点&文档:
- https://demo.mindoc.cn/docs/mindochelp
- https://www.iminho.me/wiki/docs/mindoc/
- https://doc.gsw945.com/docs/mindoc-docs/

---

### 开发&维护&使用 悉知

- 感谢作者 [lifei6671](https://github.com/lifei6671) 创造了MinDoc，并持续维护了很久。
- 作者因工作等原因，精力有限，无法花费足够的时间来持续维护mindoc，已于北京时间2021年3月23日将mindoc交给社区(github组织[mindoc-org](https://github.com/mindoc-org))维护，期待热心开发者加入[mindoc-org](https://github.com/mindoc-org)一起来维护MinDoc。
- 遇到问题请提 [Issues](https://github.com/mindoc-org/mindoc/issues )，欢迎使用者和贡献者加入QQ群 `1051164153`
<a target="_blank" href="https://qm.qq.com/cgi-bin/qm/qr?k=bHFR7P3Qp1nsSPbsTw4KN_ZpFLUAblIU&jump_from=webapi"><img border="0" src="https://pub.idqqimg.com/wpa/images/group.png" alt="MinDoc使用&amp;开发交流群" title="MinDoc使用&amp;开发交流群"></a>
- 对开发感兴趣请关注 [Development](https://github.com/mindoc-org/mindoc/projects/1):
  - [Todo List](https://github.com/mindoc-org/mindoc/projects/1#column-13554511)
  - [Work in progress](https://github.com/mindoc-org/mindoc/projects/1#column-13554512)
  - [Review in progress](https://github.com/mindoc-org/mindoc/projects/1#column-13554513)
- Mindoc基于 [beeego](https://github.com/beego/beego) 开发，beego文档地址: https://github.com/beego/beego-doc/tree/main/docs/zh
- :warning: **特别声明**:
  - 原作者 [lifei6671](https://github.com/lifei6671) 已于 2021-08-06 删除了个人捐赠信息，参见: [1a179179c1fe4d0d4db95e0b757d863aee5bf395](https://github.com/mindoc-org/mindoc/commit/1a179179c1fe4d0d4db95e0b757d863aee5bf395)
  - 截止目前(2023-03-27)，[mindoc-org](https://github.com/mindoc-org) 暂未发布任何捐赠信息，请勿轻信

---

# 安装与使用

~~如果你的服务器上没有安装golang程序请手动设置一个环境变量如下：键名为 ZONEINFO，值为MinDoc跟目录下的/lib/time/zoneinfo.zip 。~~

更多信息请查看手册： [MinDoc 使用手册](https://demo.mindoc.cn/docs/mindochelp/mindoc-summary)

对于没有Golang使用经验的用户，可以从 [https://github.com/mindoc-org/mindoc/releases](https://github.com/mindoc-org/mindoc/releases) 这里下载编译完的程序。

从源码编译需要 Go 1.27.5 或更高版本，启用 `CGO` 并安装 C 和 C++ 编译器。
> 注意: CentOS7上GLibC版本低，常规编译版本不能使用。需要自行源码编译,或使用使用musl编译版本。

## 发布包

[最新正式版](https://github.com/mindoc-org/mindoc/releases/latest)提供 Linux amd64、Linux musl amd64 和 Windows 32/64 位程序及 `SHA256SUMS`。升级前请先查看对应版本的 Release 说明。Docker 用户请查看下方的镜像部署说明，已有站点请保留自己的 Compose 配置及挂载。

维护者更新根目录 `VERSION`（例如 `v2.3.0`）并编写 `docs/releases/<版本>.md`，通过 PR 核验打包、安装及升级清单。CI 通过并合入 `master` 后，在该提交创建并推送同名附注标签。GitHub Actions 的 Release 工作流会重新打包，验证安装后上传四个包和校验文件并发布正式版。

## 升级与资源迁移

官方二进制包和 Docker 镜像内置静态资源、模板、语言包和分词词典。用户选择并下载目标版本后，首次启动会在接收请求前完成迁移。大站点请为索引重建预留维护时间和数据库事务日志空间。

### 从 v2.3.0 升级时的兼容性检查

- **启动权限**　完整的 v2.3.0 数据库可直接升级，账号保留日常读写权限即可，首次安装或更早版本缺少表和字段时仍需建表和修改表结构的权限。升级前请备份数据库和站点目录。
- **只读资源**　官方发布版支持资源目录只读和 Linux 单文件只读挂载。程序会在 `runtime/upgrade/assets/` 生成受影响目录的完整副本。指向原静态目录或其子目录的 `StaticDir` 映射会一同切换。请为副本留出空间。若由反向代理直接托管旧的 `/static` 目录，请改为转发给 MinDoc 或同步新版静态文件，再刷新 CDN 缓存。
- **运行目录**　资源可直接更新、无需生成私有副本或隔离旧导出包时，可沿用链接到其他磁盘的 `runtime`。需要写入私有升级数据时，`runtime` 应为独立目录或挂载点。请确保服务账号能读写运行目录。
- **旧导出包**　正常项目目录中的旧导出包会自动移入私有归档。若 `uploads/books/<项目编号>` 是符号链接或 Windows 目录联接，程序会提示具体目录并停止启动。请先将旧 `book.zip` 移出公开目录，再将链接改成实际目录。
- **共享缓存**　新版按站点密钥、数据库和表前缀隔离应用缓存，升级后会自动重新填充。同一站点的多实例应共用密钥，不同站点请使用独立密钥。Redis 应用缓存连接或认证失败时，首次启动暂时禁用缓存，热重载保留上次可用的缓存设置。Redis 会话配置独立生效。
- **资源维护**　启动时自动校验副本，损坏时重新生成，后续重启复用已修复的副本。没有其他实例使用副本时，程序会清理过期副本。请勿直接修改副本。修改原目录中的主题后重启即可生效。自定义文件会保留，若 `runtime/upgrade/incoming/` 不可写，程序会记录警告并跳过供合并的新版文件。
- **配置更新**　热重载时若配置解析失败，运行中的站点会保留原设置并记录错误。直接编辑配置文件时，请在重启前修正日志中提示的配置错误。数据库连接与表前缀、时区、日志、`enablexsrf`、资源映射、监听端口和会话设置在重启后生效。
- **登录和回滚**　新密码使用 Argon2id。旧密码在本地登录成功后自动迁移。系统在原有的 `member_token` 表中保存迁移凭据，保留仍有效的服务端会话。主动改密、管理员改密或重置密码后，旧重置链接全部失效，其他会话仍需重新登录。升级后首次访问受保护的私有项目可能需要重新输入项目密码或打开原分享链接。回滚旧程序时须还原同一时间点的数据库，旧程序无法验证迁移后的密码。旧版“记住登录”凭据会失效。请及时修改安装时的管理员初始密码。
- **站点配置**　设置对外访问的完整 `baseurl`，反向代理应只接受站点域名。单实例自动生成登录签名密钥 `runtime/remember.key`，请持久化并限制读取权限。多实例应为所有实例配置同一高强度随机 `app_key` 或 `MINDOC_APP_KEY`。
- **文章密码**　升级前已解锁的密码文章需要重新输入一次访问密码。作者修改访问密码后，原授权对正文和附件同时失效。
- **第三方登录**　企业微信和钉钉的授权回调需要发起登录的浏览器会话。请同步升级自定义主题的 `views/account/auth2_callback.tpl`，绑定与自动注册均使用 POST 并提交页面中的 `flow` 字段。授权凭据与密码重置链接分开校验。授权状态和待绑定凭据分别有效 15 分钟，使用后删除，过期记录在下次发起授权时清理。升级前已打开的授权窗口需重新发起登录。自动注册不再分配通用密码。旧账号若登录名与绑定的第三方用户 ID 相同，且仍使用旧版自动注册密码，请通过第三方登录、邮箱重置或管理员设置新密码。LDAPS 会校验证书和主机名，使用私有 CA 时请先将证书加入系统信任库。
- **自定义 HTTP 认证**　旧配置未指定 `http_login_sign` 时沿用 `legacy`，只为兼容原有接口。两种模式都需要非空共享密钥，接口地址的查询参数不能重复表单中的 `account`、`password`、`time`、`sn`。旧版 MD5 签名无法保护明文传输的密码，请使用 HTTPS、更换示例密钥，并在认证服务支持后切换到 HMAC。新配置默认 `hmac-sha256`，须设置 HTTPS 地址和独立的 `http_login_secret`。服务端取 `account`、`password`、`time` 三个字段，按 Go `url.Values.Encode()` 的顺序和转义方式编码，以共享密钥计算 HMAC-SHA256，将小写十六进制结果与 `sn` 做恒定时间比较，并检查 Unix 秒时间戳的有效期。接口直接返回 HTTP 200 和 JSON 数字字段 `errcode=200` 表示认证成功。不会跟随重定向或自动切回旧签名。
- **邮件**　找回密码需要配置含协议和域名的完整 `baseurl`（二级目录需包含路径前缀）。仅配置相对路径或留空时，系统会拒绝发送重置邮件。`NONE` 支持不提供 AUTH 的匿名中继。提供 AUTH 且使用账号凭据时，须支持 STARTTLS 或使用 `SSL`。重置链接按 `mail_expired` 设置的分钟数过期，`mail_number` 按登记邮箱限制每小时申请次数。
- **导入导出**　自定义 `views/book/index.tpl` 需在上传时提交 `privately_owned`，公开为 `0`，私有为 `1`。未指定或值无效时按私有导入。ZIP 导入上限为 10,000 个条目，单文件 32 MiB，解压总量 128 MiB。附件遵循 `upload_file_ext`。ZIP 导入和 Markdown 导出保留外部图片链接。电子书转换不跟随图片重定向，排除本机及内网地址，仅下载不超过 32 MiB 的 PNG、JPEG、GIF、WebP 和 BMP。与站点或图片 CDN 配置的协议、主机、端口和路径前缀匹配的本站上传图片直接从本地打包，内网部署也适用。其他内网图片请先上传到本站。
- **编辑器**　升级后清理 CDN 缓存并刷新编辑页面。超长代码块会保留原文，跳过自动高亮。

### 升级已有站点

**旧版 Docker 用户请先核对挂载。** 若容器使用 `/mindoc-sync-host`，请在重建前停机，从旧容器的 `/mindoc` 导出实际配置和数据。旧同步目录可能只有上一次启动时的副本。下面用名为 `mindoc` 的旧容器演示，宿主机使用全新备份目录。

```sh
docker stop mindoc
backup=$(mktemp -d)
docker cp mindoc:/mindoc/. "$backup/"
echo "$backup"
```

核对配置中的数据库位置和最后修改时间。外部数据库需单独备份。将已核实的 `conf`、`static`、`views`、`uploads`、`runtime`、`database` 分别挂载到新容器的 `/mindoc/` 下，替换旧同步挂载。不要将整个备份目录挂到 `/mindoc`。保留旧容器和备份，直到升级验收完成。仅靠旧同步目录无法判断哪一份数据最新，新镜像检测到这种挂载会停止启动。

1. 停止旧实例和写入，备份数据库、原程序、`conf`、`static`、`views`、`lib`、`uploads` 和 `runtime`。不要让新旧实例同时写入。多实例应先启动一个新实例，确认迁移完成后再启动其余实例。
2. 二进制部署只替换工作目录下的可执行文件，保留原文件名、配置和启动参数。Linux 解压后请检查可执行权限。正常启动即可，无需重新安装或手动运行 `reindex`。
3. Docker Compose 部署保留原项目和挂载。使用镜像的站点将 `image` 改为目标版本并执行下列命令。使用本地镜像时跳过拉取。使用仓库构建示例的站点先从目标版本的干净源码构建镜像。

   ```sh
   docker compose pull mindoc
   docker compose up -d mindoc
   docker compose logs -f mindoc
   ```

   使用 `docker run` 时请先核对旧容器的所有卷，包括匿名卷，重建时继续挂载原来的数据库、配置、模板、静态资源、上传及运行目录。未挂载的数据需先从旧容器备份。不要执行 `down -v`。
4. 检查启动日志和自定义资源提示，验证登录、搜索、编辑器公式和下载。使用外部 CDN 时同步更新受影响的资源并刷新缓存。

### 自动迁移范围

- Docker 启动时保留已有的 `conf/app.conf`。缺少该文件时，需要可写的 `conf`，优先使用挂载目录的 `conf/app.conf.example`，其次使用镜像内置模板。请保持 `runtime`、`uploads` 和 SQLite 数据库所在目录可写。`static`、`views` 和已有配置可只读。
- 完整 v2.3.0 数据库只需要日常读写权限，包括 PostgreSQL 对应序列的使用权限。首次安装或旧库缺少表、列时才需要建表或修改表结构。更早版本缺少 `published_markdown` 时会补齐该列，保留草稿和已发布 HTML。文档重新发布前，读者导出的 Markdown 使用已发布 HTML，编辑者仍可导出草稿。运行过含 `auth2_flow` 表的中间版本时，程序会清理本站已停用的临时授权记录。
- 发布版按路径和内容校验官方文件，只更新已识别的旧版文件并补齐缺失项。保留现有 `conf/app.conf` 和自定义文件。同名文件有修改时，日志会提示将新版副本放入 `runtime/upgrade/incoming/`。请按差异合并，尤其注意自定义编辑器脚本和模板。生成副本时可读取指向同一资源目录内的相对符号链接。越界链接、循环链接和特殊文件会阻止副本生成，需按日志核对。
- 旧版共享导出包 `uploads/books/<项目 ID>/book.zip` 会先复制到 `runtime/upgrade/legacy-exports/`，写入成功后再移除原文件。请勿将 `runtime` 映射为公开静态目录。其他上传文件、会话及自定义主题不受影响。文件缓存会使用独立的 `beego-sha256` 子目录。
- 系统只在缺少对应版本记录时全量重建已发布内容的搜索索引。索引和 `migrations` 表中的完成记录在同一个事务内提交。正常重启不会再次全量重建。需要强制重建时，停服后执行 `./mindoc reindex` 或 `docker compose run --rm --no-deps mindoc reindex`。

### 失败重试与回滚

如果成员表为空而其他表仍有数据，Docker 启动和 `install` 会停止初始化，避免为已有站点创建默认管理员。请核对数据库连接、表前缀和备份完整性，恢复匹配的成员数据后重试。

迁移失败时服务不会对外提供访问。根据日志修复权限、磁盘空间、词典或数据库问题后重新启动。索引事务会回滚，已完成的文件更新和表结构变更会保留，重试时继续检查。请勿删除整个缓存、会话或上传目录。部分旧版本在 Linux 创建的 `uploads`、`uploads/books` 或项目子目录缺少目录执行权限。若日志提示无法访问，先核对所有权，仅为运行服务的账号补齐对应目录的读取、遍历和必要的写入权限。

回滚时停止新版，恢复原程序、配套资源与对应数据库备份，先保全升级后新增的数据。若保留新版数据库并恢复旧版写入，需在停机备份后将文档表的 `published_markdown` 置为 `NULL`，防止旧版更新正文后仍导出过时快照。再次升级前停服运行新版 `reindex`，并为文件缓存使用新目录。不要重新公开历史导出包。

## 常规编译
```bash
# 克隆源码
git clone https://github.com/mindoc-org/mindoc.git
# go包安装
go mod tidy -v
# 从干净的源码目录构建内置资源的发布版，SQLite 需要启用 CGO
go build -tags mindoc_release -ldflags "-w" -o mindoc .
# 数据库初始化(此步骤执行之前，需配置`conf/app.conf`)
./mindoc install
# 执行
./mindoc
# 开发阶段运行
bee run
```

开发时不带 `mindoc_release` 标签的构建使用工作目录中的资源，由源码更新负责同步。发布前在包含历史标签的干净仓库执行 `python3 tools/asset-history.py` 并核对 `internal/upgrade/stock.json`。仅将官方原始文件纳入发布包。

## 手动更新旧版数据库配置
```base
./mindoc update
```

MinDoc 如果使用MySQL储存数据，则编码必须是`utf8mb4_general_ci`。请在安装前，把数据库配置填充到项目目录下的 `conf/app.conf` 中。

如果使用 `SQLite` 数据库，则直接在配置文件中配置数据库路径即可.

全新安装执行 `install` 时，如果没有 `conf/app.conf`，会从示例生成。使用外部数据库时请先配置连接信息。

**默认程序会自动初始化一个超级管理员用户：admin 密码：123456 。请登录后重新设置密码。**

## Linux系统中不依赖gLibC的编译方式

### 安装 musl-gcc
```bash
# 手动安装
wget -c http://musl.libc.org/releases/musl-1.2.2.tar.gz
tar -xvf musl-1.2.2.tar.gz
cd musl-1.2.2
./configure
make
sudo make install
# apt 安装
sudo apt install musl-tools
```


### 使用 musl-gcc 编译 mindoc
```bash
go mod tidy -v
export GOARCH=amd64
export GOOS=linux
# 设置使用musl-gcc
export CC=/usr/local/musl/bin/musl-gcc
# 设置版本
export TRAVIS_TAG=temp-musl-v`date +%y%m%d`
go build -tags mindoc_release -v -o mindoc_linux_musl_amd64 -ldflags="-linkmode external -extldflags '-static' -w -X 'github.com/mindoc-org/mindoc/conf.VERSION=$TRAVIS_TAG' -X 'github.com/mindoc-org/mindoc/conf.BUILD_TIME=`date`' -X 'github.com/mindoc-org/mindoc/conf.GO_VERSION=`go version`'"
# 验证
./mindoc_linux_musl_amd64 version
```

## Windows 上后台运行
 使用 [mindoc-daemon](https://github.com/mindoc-org/mindoc-daemon)


```ini
#邮件配置-示例
#是否启用邮件
enable_mail=true
#smtp服务器的账号
smtp_user_name=admin@iminho.me
#smtp服务器的地址
smtp_host=smtp.ym.163.com
#密码
smtp_password=1q2w3e__ABC
#端口号
smtp_port=25
#邮件发送人的地址
form_user_name=admin@iminho.me
#邮件有效期30分钟
mail_expired=30
```


# 使用Docker部署
从启用 GHCR 的首个正式版本起，镜像 `ghcr.io/mindoc-org/mindoc` 同时包含 Linux amd64、arm64。Docker 按主机架构自动选择。生产环境建议使用 Release 对应的完整版本标签。历史版本不会自动补发镜像，也可从对应标签的干净源码执行 `docker compose build mindoc`。

```bash
# 在已发布镜像的正式版本源码目录中执行
docker pull "ghcr.io/mindoc-org/mindoc:$(cat VERSION)"
```

使用预构建镜像时，把 `docker-compose.yml` 中的 `build: .` 替换为 `image: ghcr.io/mindoc-org/mindoc:版本标签`，保留原有六个数据目录、端口及环境变量。不要删除卷。旧版 `/mindoc-sync-host` 部署需先按上文备份并迁移。

### 镜像发布与验收

PR 在原生 amd64、arm64 环境构建和验证，使用本地目录演练发布，不推送镜像。CI 覆盖全新安装、非 root 只读部署、自定义文件、v2.3.0 非默认数据库升级及连续三次重启。每次启动都通过 HTTP 登录并检查旧草稿、Markdown ZIP 和 EPUB、PDF、MOBI、DOCX 下载。

Trivy 必须识别 Ubuntu 软件包和当前架构的 MinDoc 二进制文件，有可修复的高危或严重漏洞会阻止推送。独立安装的 Calibre 按实际版本用 Grype 检查已知漏洞，高危或严重结果会阻止推送。仅对 9.21.0 的三个旧挂载助手告警（CVE-2011-4124、4125、4126），在镜像内核实不含挂载助手及特权程序后逐条记录为不适用。

正式版本标签通过现有 Release 校验后启动构建。GitHub Release 发布成功且两个架构均通过验证后，才将同一批镜像组合为多架构清单，推送版本标签，当前最新正式版同时更新 `latest`。版本标签及 `latest` 的写入串行执行。首次发布后维护者需确认 GHCR 包的可见性为 Public，匿名用户才能直接拉取。

如果只有镜像发布失败，30 天内优先重跑失败的任务，复用正式版归档。归档不可用时，可对包含此流程且已有正式 Release 的标签执行 `gh workflow run release.yml --ref <正式版本标签>`，从对应源码重新构建、扫描、验证并补发镜像。手动补发不会重建 GitHub Release 或再次上传二进制包。

### Docker 导出与字体

只读根目录部署需保证 `/mindoc/runtime` 可写。容器在系统临时目录或用户主目录不可写时使用该卷中的私有目录。旧配置显式指定的 `TMPDIR` 需保持可写。使用 Compose 示例时，启用电子书导出需设置 `MINDOC_ENABLE_EXPORT=true`。

镜像内置文泉驿中文字体，不再分发宋体。依赖 SimSun 的自定义模板可能出现换行和分页变化。如持有相应使用授权，请将宿主机的字体只读挂载到容器，例如把以下条目追加到原有 `volumes` 列表，保留所有原有数据卷。

```yaml
- /path/to/simsun.ttc:/usr/local/share/fonts/simsun.ttc:ro
```

### 常用环境变量

在启动镜像时需要提供如下的常用环境变量(全部支持的环境变量请参考: [`conf/app.conf.example`](https://github.com/mindoc-org/mindoc/blob/master/conf/app.conf.example))：
```ini
MINDOC_DB_ADAPTER           sqlite3、mysql 或 postgres
MINDOC_DB_HOST              数据库主机
MINDOC_DB_PORT              数据库端口
MINDOC_DB_DATABASE          数据库名称或 SQLite 文件路径
MINDOC_DB_USERNAME          数据库账号
MINDOC_DB_PASSWORD          数据库密码
MINDOC_PORT                 程序监听端口
MINDOC_ENABLE_EXPORT        开启导出，默认 false
```

### docker-compose 一键安装

1. 修改配置文件
    修改`docker-compose.yml`中的配置信息，主要修改`volumes`节点，将现有数据目录映射到容器内。
    `environment`节点，配置自己的环境变量。
    
2. 一键完成所有环境搭建
    
    > docker-compose up -d
3. 浏览器访问
    > http://localhost:8181/

    整个部署完成了
4. 常用命令参考
   - 启动
        
        > docker-compose up -d
   - 停止
        
        > docker-compose stop
   - 重启
        
        > docker-compose restart
   - 停止删除容器，释放所有资源
        
        > docker-compose down
   - 删除并重新创建
        > docker-compose -f docker-compose.yml down && docker-compose up -d
        > 
        > 更多 docker-compose 的使用相关的内容 请查看官网文档或百度
   
#### MCP服务器对接指导
1. 请在配置文件中启用MCP服务器功能
在配置文件`app.conf`中添加或修改为如下内容：
```
# MCP Server 功能
enable_mcp_server="${MINDOC_ENABLE_MCP_SERVER||true}"
mcp_api_key="${MINDOC_MCP_API_KEY||demo-mcp-api-key}"
```
说明：
`enable_mcp_server`为是否启用MCP服务器功能，默认为true。
`mcp_api_key` 为MCP服务器的API密钥，示例配置中默认为`demo-mcp-api-key`，可根据需求自行修改。

2. 在Dify等AI应用或其他可调用MCP服务器的项目配置中添加如下Mindoc配置
```json
{
  "mindoc": {
    "transport": "streamable_http",
    "url": "http://127.0.0.1:8181/mcp/?api_key=demo-mcp-api-key",
    "headers":{},
    "timeout":600
  }
}
```
说明：
`transport`为传输方式，目前支持`streamable_http`。
`url`为Mindoc的MCP服务地址，示例配置中Endpoint默认为`http://127.0.0.1:8181`，默认的API密钥为`demo-mcp-api-key`，可自行修改为对接时项目实际使用的Endpoint和API密钥。

# 项目截图

**创建项目**

![创建项目](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/create.png?raw=true)

**项目列表**

![项目列表](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/project_list.png?raw=true)

**项目概述**

![项目概述](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/intro.png?raw=true)

**项目成员**

![项目成员](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/member.png?raw=true)

**项目设置**

![项目设置](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/project_setting.png?raw=true)

**基于Editor.md开发的Markdown编辑器**

![基于Editor.md开发的Markdown编辑器](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/editor_md.png?raw=true)

**基于wangEditor开发的富文本编辑器**

![基于wangEditor开发的富文本编辑器](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/wang_editor.png?raw=true)


**基于cherryMarkdown开发的编辑器**

![基于cherry-markdown开发的编辑器](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/cheery-markdown.png?raw=true)

**项目预览**

![项目预览](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/preview.png?raw=true)

**超级管理员后台**

![超级管理员后台](https://github.com/mindoc-org/mindoc/blob/master/uploads/docs/admin.png?raw=true)


# 使用的技术(TODO: 最新技术栈整理中，使用的第三方库升级中)

- [Beego](https://github.com/beego/beego) ~~1.10.0~~
- MySQL 5.6
- [editor.md](https://github.com/pandao/editor.md) Markdown 编辑器
- [cherry-markdown](https://github.com/Tencent/cherry-markdown) Cherry Markdown Writer
- [Bootstrap](https://github.com/twbs/bootstrap) 3.2
- [jQuery](https://github.com/jquery/jquery) 库
- [WebUploader](https://github.com/fex-team/webuploader) 文件上传框架
- [NProgress](https://github.com/rstacruz/nprogress) 库
- [jsTree](https://github.com/vakata/jstree) 树状结构库
- [Font Awesome](https://github.com/FortAwesome/Font-Awesome) 字体库
- [Cropper](https://github.com/fengyuanchen/cropper) 图片剪裁库
- [layer](https://github.com/sentsin/layer) 弹出层框架
- [highlight.js](https://github.com/highlightjs/highlight.js) 代码高亮库
- ~~to-markdown~~[Turndown](https://github.com/domchristie/turndown) HTML转Markdown库
- ~~quill 富文本编辑器~~
- [wangEditor](https://github.com/wangeditor-team/wangEditor) 富文本编辑器
  - 参考
    - [wangEditor v4.7 富文本编辑器教程](https://www.bookstack.cn/books/wangeditor-4.7-zh)
    - [扩展菜单注册太过繁琐 #2493](https://github.com/wangeditor-team/wangEditor/issues/2493)
  - 工具： `https://babeljs.io/repl` + `@babel/plugin-transform-classes`
- [Vue.js](https://github.com/vuejs/vue) 框架
- [MCP-Go](https://github.com/mark3labs/mcp-go)


# 主要功能

- 项目管理，可以对项目进行编辑更改，成员添加, 项目排序等。
- 文档管理，添加和删除文档等。
- 评论管理，可以管理文档评论和自己发布的评论。
- 用户管理，添加和禁用用户，个人资料更改等。
- 用户权限管理 ， 实现用户角色的变更。
- 项目加密，可以设置项目公开状态，私有项目需要通过Token访问。
- 站点配置，多语言切换, 可开启匿名访问、验证码等。

# 参与开发

我们欢迎您在 MinDoc 项目的 GitHub 上报告 issue 或者 pull request。

如果您还不熟悉GitHub的Fork and Pull开发模式，您可以阅读GitHub的文档（https://help.github.com/articles/using-pull-requests） 获得更多的信息。

# 关于作者[lifei6671](https://github.com/lifei6671)

一个不纯粹的PHPer，一个不自由的 gopher 。


# 部署补充
- 若内网部署，draw.io无法使用外网，则需要用tomcat运行war包，见（https://github.com/jgraph/drawio） 从release下载，之后修改markdown.js的TODO行对应的链接即可
- 为了护眼，简单增加了编辑界面的主题切换，见editormd.js和markdown_edit_template.tpl
- (需重新编译项)为了对已删除文档/文档引用图片删除文字后，对悬空无引用的图片/附件进行清理，增加了清理接口，需重新编译
     - 编译后除二进制文件外还需更新三个文件: conf/lang/en-us.ini,zh-cn.ini; attach_list.tpl
     - 若不想重新编译，也可通过database/clean.py，手动执行对无引用图片/附件的文件清理和数据库记录双向清理。
- 若采用nginx二级部署，以yourpath/为例，需修改
     - conf/app.conf 可设置 `baseurl="/yourpath"`。启用邮件找回密码或第三方登录时，请使用完整地址，如 `baseurl="https://docs.example.org/yourpath"`。
     - static/js/kancloud.js文件中`url: "/comment/xxxxx` => `url: "/yourpath" + "/comment/xxxxx`, 共两处

     - nginx端口代理示例:
     ```
     增加
     location  /yourpath/ {
          rewrite ^/yourpath/(.*) /$1  break;
          proxy_pass http://127.0.0.1:8181;
     }
     ```
     注意使用的是127.0.0.1，根据自身选择替换，如果nginx是docker部署，则还需要在docker中托管运行mindoc，具体参考如下配置:
     - docker-compose代理示例(docker-nginx代理运行mindoc)
     ```
     version: '3'
     services:
       mynginx:
       image: nginx:latest
       ports:
         - "8880:80"
       command: 
         - bash
         - -c
         - |
             service nginx start
             cd /src/mindoc/ && ./mindoc
       volumes:
         - ..:/src
         - ./nginx:/etc/nginx/conf.d
     ```

     目录结构
     ```
     onefolder
     |
       - docker
       |
         - docker-compose.yml
         - nginx
         |
           - mynginx.conf
       
       - mindoc
       |
         - database/
         - conf/
         - ...
     ```
