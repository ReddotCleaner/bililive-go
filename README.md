# Bililive-go
[![CI](https://github.com/bililive-go/bililive-go/actions/workflows/tests.yaml/badge.svg?branch=master)](https://github.com/bililive-go/bililive-go/actions/workflows/tests.yaml)
[![Go Report Card](https://goreportcard.com/badge/github.com/bililive-go/bililive-go)](https://goreportcard.com/report/github.com/bililive-go/bililive-go)
[![Github release](https://img.shields.io/github/release/bililive-go/bililive-go.svg)](https://github.com/bililive-go/bililive-go/releases/latest)
[![Docker Pulls](https://img.shields.io/docker/pulls/chigusa/bililive-go.svg)](https://hub.docker.com/r/chigusa/bililive-go/)
[![Bilibili](https://img.shields.io/badge/%E5%93%94%E5%93%A9%E5%93%94%E5%93%A9-%E6%9C%AA%E6%9D%A5%E7%A7%91%E6%8A%80%E7%8E%8B%E8%80%81%E8%8F%8A%E5%BD%95%E6%92%AD%E7%BB%84-ebb8d0.svg)](https://space.bilibili.com/18578203/)

Bililive-go是一个支持多种直播平台的直播录制工具   

### 第三方生态

> 安全提示：Bililive-go 未审计任何第三方代码的安全性、合规性和可用性。是否安装或使用来自第三方的脚本、插件、扩展等内容，请自行判断并承担相应风险。
>
> 社区维护的第三方生态项目列表见：[docs/third-party.md](docs/third-party.md)

![image](docs/screenshot.webp)

## 支持网站

<table>
    <tr align="center">
        <th>站点</th>
        <th>url</th>
        <th>支持情况</th>
        <th>cookie</th>
    </tr>
    <tr align="center">
        <td>Acfun直播</td>
        <td>live.acfun.cn</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>哔哩哔哩直播</td>
        <td>live.bilibili.com</td>
        <td>✅ 支持</td>
        <td>✅ 支持</td>
    </tr>
    <tr align="center">
        <td>战旗直播</td>
        <td>www.zhanqi.tv</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>斗鱼直播</td>
        <td>www.douyu.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>虎牙直播</td>
        <td>www.huya.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>CC直播</td>
        <td>cc.163.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>一直播</td>
        <td>www.yizhibo.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>OPENREC</td>
        <td>www.openrec.tv</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>企鹅电竞</td>
        <td>egame.qq.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>浪live</td>
        <td>play.lang.live & www.lang.live</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>花椒</td>
        <td>www.huajiao.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>抖音直播</td>
        <td>live.douyin.com</td>
        <td>✅ 支持</td>
        <td>✅ 支持</td>
    </tr>
    <tr align="center">
        <td>猫耳</td>
        <td>fm.missevan.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>克拉克拉</td>
        <td>www.hongdoufm.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>YY直播</td>
        <td>www.yy.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>微博直播</td>
        <td>weibo.com</td>
        <td>✅ 支持</td>
        <td></td>
    </tr>
    <tr align="center">
        <td>SOOP</td>
        <td>play.sooplive.com</td>
        <td>✅ 支持</td>
        <td>✅ 支持</td>
    </tr>
</table>

### cookie 在 config.yml 中的设置方法

cookie的设置以域名为单位。比如想在录制抖音直播时使用 cookie，那么 `config.yml` 中可以像下面这样写：
```
cookies:
  live.douyin.com: __ac_nonce=123456789012345678903;name=value
```
这里 name 和 value 只是随便举的例子，用来说明当添加超过一条 cookie 的键值对时应该用分号隔开。
至于具体应该添加哪些键，就需要用户针对不同网站自己获取了。

## 在网页中修改设置

点击网页左边的 `设置` 可以在线修改项目的配置文件，之后点击页面下面的 `保存设置` 按钮保存设置。
如果保存后窗口提醒设置保存成功，那就是配置文件已经被写入磁盘了。如果是保存失败，那可能是配置文件格式问题或者遇到程序 bug，总之磁盘上的配置文件没变。

在网页中即使保存配置成功也不一定表示相应的配置会立即生效。
有些配置需要停止监控后再重新开始监控才会生效，有些配置也许要重启程序才会生效。

“直播间设置”中的仅录制音频、清晰度和昵称保存后会同步到运行中的直播间，新参数从下一次录制开始采用；正在写入的录制文件不会中途切换格式。需要立即采用时，可停止并重新开始录制。
在程序外直接编辑配置文件不会自动重载，需要重启程序。

### 虎牙弹幕录制

在网页的 `弹幕` 页面开启全局或虎牙房间的 `录制弹幕`，下次录制时会生成与视频同名的 `.ass` 字幕。展开正在录制的直播间，点击 `实时弹幕` 即可查看新消息。数字房间号和别名链接都可使用，无需登录虎牙。

`虎牙录制内容` 中的 `礼物消息` 默认开启，关闭后只录制普通弹幕。使用 YAML 时，对应的配置项为 `danmaku_enable` 和 `danmaku.record_huya_gift`。字幕和实时面板默认隐藏昵称，可通过 `显示弹幕发送人`（`danmaku.show_username`）开启。

## 录制完成后转码为 MKV (H.265)

默认关闭。开启后，每个录制文件写完（后处理管道里的 `convert_mkv_hevc` 阶段）会自动用 ffmpeg 转码为 **MKV 容器 + H.265/HEVC 视频**。可以在网页 `设置` → `录制完成后动作` 里配置，也可以直接改 `config.yml`：

```yaml
on_record_finished:
  convert_to_mkv_hevc: true        # 总开关，默认 false
  mkv_hevc_codec: libx265          # 视频编码器，默认 libx265；也可用 hevc_nvenc / hevc_qsv / hevc_vaapi 等
  mkv_hevc_crf: "26"               # 质量值，越小画质越高、体积越大，默认 26
  mkv_hevc_preset: medium          # 编码预设，默认 medium，留空则不传 -preset
  mkv_hevc_audio_codec: copy       # 音频编码器，默认 copy（直接复制音频流）
  mkv_hevc_extra_args: ""          # 额外 ffmpeg 参数，追加在输出文件之前，例如 -pix_fmt yuv420p10le
  mkv_hevc_delete_source: false    # 转码成功后删除源文件，默认 false
  mkv_hevc_max_concurrent: 1       # 同时转码的文件数上限，默认 1
  mkv_hevc_output_dir: ""          # 输出目录，默认空（与源文件同目录）；相对路径如 hevc；绝对路径如 /hevc
  mkv_hevc_merge_segments: false   # 合并同场分段后只转码一次，默认 false
  mkv_hevc_merge_gap: 10m          # 合并间隔，相邻分段间隔小于该值视为同一场，默认 10m
```

行为说明：

* **ffmpeg 路径** 复用全局/平台/直播间的 `ffmpeg_path`，未设置时使用自动下载或系统 PATH 中的 ffmpeg。所选编码器必须被该 ffmpeg 支持，否则转码失败。
* **异步排队**：转码在后台后处理任务中执行，不会阻塞下一次录制。所有直播间共用一个全局并发上限 `mkv_hevc_max_concurrent`，超出的文件排队等待。
* **输出文件**：与源文件同目录、同名，扩展名为 `.mkv`。源文件本身已是 `.mkv`（例如开启了弹幕烧录）时输出为 `xxx.hevc.mkv`，绝不覆盖源文件。先写入隐藏的临时文件 `.hevc_converting_xxx.mkv`，成功后再重命名。
* **输出目录** `mkv_hevc_output_dir`：
  * 留空（默认）：输出到源文件所在目录。
  * 相对路径，如 `hevc`：输出到 `<源文件目录>/hevc/`。
  * 绝对路径，如 `/hevc`：输出到 `/hevc/<源文件目录相对 out_put_path 的路径>/`，保留按主播分目录的结构；源文件不在 `out_put_path` 之下时直接输出到 `/hevc/`。
  * 目录不存在时自动创建；临时文件也写在目标目录中。若目标文件已存在，改用 `<基名>.hevc.mkv`，不覆盖已有文件。
  * Docker 中绝对路径指容器内路径，需要把对应宿主机目录挂载进容器（例如 `-v /mnt/hevc:/hevc`）。
* **失败处理**：转码失败（ffmpeg 报错、编码器不可用等）时清理临时文件、保留原文件，并把 ffmpeg 的 stderr 末尾写入日志；该文件不会被删除，后续阶段（上传等）仍会处理原文件。
* **分段录制**：一场直播被分成多个文件时，每个已完成的文件各自转码为同名 `.mkv`；某个分段失败不影响其他分段。
* **合并同场分段** `mkv_hevc_merge_segments: true`（适合网络差、一场直播经常被切成几段的主播）：
  * 每个分段照常执行 FLV 修复、转 MP4、烧录字幕，然后不立即转码，而是登记到该直播间的“待合并组”（任务列表显示“等待合并分段”）。
  * 同一直播间的分段只要间隔小于 `mkv_hevc_merge_gap`（默认 `10m`）就算同一场。最后一个分段结束后，直播间**不在录制中**且持续 `mkv_hevc_merge_gap` 没有新分段，才开始合并；直播间仍在录制（包括断线重连中）时会一直等待。
  * 合并时按录制顺序用 ffmpeg concat 解复用器（`-fflags +genpts`）拼接，按上面的编码器/质量/预设/音频/额外参数/输出目录只转码一次，输出文件以第一个分段命名（任务列表显示“合并转码MKV(H.265)”）。只有一个分段时与普通转码相同。
  * 拼接前会检查各分段的视频编码、分辨率、音频编码/采样率/声道，不一致（比如中途切换了清晰度）或合并失败、合并结果时长明显短于各段之和时，自动改为逐个转码，原分段不会丢失。
  * 开启后，封面、云上传、自定义命令改为在合并任务里对合并结果执行；`mkv_hevc_delete_source` 只在合并（或回退的逐个转码）成功后才删除原分段。
  * 待合并组保存在数据库里，程序重启后继续等待；启动时已经超过合并间隔的组会立即合并。
  * 限制：判断“是否同一场”只看间隔，不看直播标题；某个分段在前置阶段失败时，要在任务列表里重试成功后才会加入合并组；如果分段在合并组到期合并后才重试成功，它会成为新的一组。
* **与其他阶段的顺序**：位于 `convert_to_mp4`、`burn_subtitles` 之后，`save_cover`、云上传、自定义命令之前，只转码处理链末端的文件，不会对同一场直播中间产物（如先转成 mp4 的 flv）重复转码。
* **已是 H.265 的源**：若源视频已经是 HEVC 且没有设置额外参数，只做转封装（`-c:v copy`），不会二次有损编码；源文件已经是 MKV + HEVC 时直接跳过。
* **删除源文件**：`mkv_hevc_delete_source: true` 时，转码成功的源文件会被标记，待整个后处理管道全部成功后才删除。
* **硬件编码**：`mkv_hevc_crf` 会按编码器映射为对应参数（libx265 → `-crf`，hevc_nvenc → `-rc vbr -cq`，hevc_qsv → `-global_quality`，hevc_vaapi → `-qp`）；其他编码器不会自动加质量参数，请用 `mkv_hevc_extra_args` 指定。hevc_vaapi 通常还需要 `-vaapi_device /dev/dri/renderD128 -vf format=nv12,hwupload`。
* 自定义命令 `custom_commandline` 非空时整个内置后处理管道（含本功能）不会运行，这是原有行为。

> **Docker 提示**：amd64/arm64 镜像不预装 ffmpeg，运行时自动下载 BtbN 的 gpl 构建（通常包含 libx265、NVENC 等编码器）；arm/v7 镜像使用 apt 安装的 Debian ffmpeg。如果通过 `ffmpeg_path` 指定了不带 libx265 的 ffmpeg，转码会失败并保留原文件，可用 `ffmpeg -encoders | grep 265` 确认。使用 `hevc_nvenc` / `hevc_qsv` / `hevc_vaapi` 时，容器还需要透传对应的 GPU 设备。

## 网页播放器

点击对应直播间行右边的 `文件` 链接可以跳转到对应直播间的录播目录中。  
当然你点左边的 `文件` 一路找过去也行。

https://github.com/bililive-go/bililive-go/assets/2352900/6453900c-6321-417b-94f2-d65ec2ab3d7e

## 新增通知服务

新增了 Telegram、ntfy 通知服务，用户可以在 Telegram、ntfy 中收到直播开始、结束、异常等通知。

有关通知服务的更多信息，请参阅 [通知服务文档](docs/notify.md)。


## Grafana 面板

docker compose 用户可以取消项目根目录下 `docker-compose.yml` 文件中 prometheus 和 grafana 部分的注释以启用统计面板。  
这里是 [设置说明](docs/grafana.md)

非 docker compose 用户需要自行部署 prometheus 和 grafana。  
这里是 [一些建议](docs/grafana.md#%E6%89%8B%E5%8A%A8%E5%AE%89%E8%A3%85%E7%AC%94%E8%AE%B0)

![image](https://github.com/bililive-go/bililive-go/raw/master/docs/dashboard.webp)


## 依赖
* [ffmpeg](https://ffmpeg.org/)

## 安装和使用

### Windows
https://github.com/bililive-go/bililive-go/wiki/Install-Windows

### macOS
https://github.com/bililive-go/bililive-go/wiki/Install-macOS

### Linux
https://github.com/bililive-go/bililive-go/wiki/Install-Linux

### docker

使用 https://hub.docker.com/r/chigusa/bililive-go 镜像创建容器运行，也可使用 GHCR 镜像 `ghcr.io/bililive-go/bililive-go`。

例如：
```
docker run --restart=always -v ~/config.yml:/etc/bililive-go/config.yml -v ~/Videos:/srv/bililive -p 8080:8080 -d chigusa/bililive-go
```

如果无法访问 Docker Hub，可使用 GHCR 镜像：
```
docker run --restart=always -v ~/config.yml:/etc/bililive-go/config.yml -v ~/Videos:/srv/bililive -p 8080:8080 -d ghcr.io/bililive-go/bililive-go
```

### docker compose

使用项目根目录下的 `docker-compose.yml` 配置文件启动 docker compose 运行。

例如：
```
docker compose up
```
此时默认使用 `config.docker.yml` 文件作为程序的配置文件，`Videos/` 目录作为录制视频的输出目录。

NAS 用户使用系统自带 GUI 创建 docker compose 的情况请参考群晖用 docker compose 安装 bgo 的 [图文说明](./docs/Synology-related.md#如何用-docker-compose-安装-bgo)

## 常见问题
[docs/FAQ.md](docs/FAQ.md)

## 开发环境搭建

支持 Windows、macOS、Linux 原生开发，无需 WSL。

### 前置要求

| 工具 | 版本要求 | 说明 |
|------|----------|------|
| [Go](https://golang.org/dl/) | 1.25+ | 后端开发语言 |
| [GNU Make](https://www.gnu.org/software/make/) | 4.0+ | 构建工具（见下方安装说明） |
| [Node.js](https://nodejs.org/) | 18+ | 前端构建 |
| [Git](https://git-scm.com/) | - | 版本控制 |
| [FFmpeg](https://ffmpeg.org/) | - | 可选，用于视频处理（程序会自动下载） |

### 安装 GNU Make

**Windows（推荐 Scoop）：**
```powershell
# 安装 Scoop（如果没有）
Set-ExecutionPolicy -ExecutionPolicy RemoteSigned -Scope CurrentUser
Invoke-RestMethod -Uri https://get.scoop.sh | Invoke-Expression

# 安装 Make
scoop install make
```

> ⚠️ Windows 上的 GnuWin32 Make（3.81）版本过旧，会导致编码问题。请使用 Scoop 或 Chocolatey 安装新版。

**macOS：** 系统自带 Make，或 `brew install make`

**Linux：** `sudo apt install make`（Debian/Ubuntu）

### 快速开始

```bash
# 1. 克隆代码
git clone https://github.com/bililive-go/bililive-go.git
cd bililive-go

# 2. 安装开发工具（delve 调试器、gopls 语言服务器等）
go generate ./tools/devtools.go

# 3. 安装前端依赖并构建
cd src/webapp && npm install && cd ../..
go run ./build.go build-web

# 4. 运行开发版本
go run ./build.go dev
```

### 使用 VSCode 开发

项目提供了预配置的 VSCode 调试模板。推荐的调试配置依赖任务配置，需要同时复制两个文件：

```bash
# 复制调试配置模板（两个文件都需要）
cp .vscode/launch.example.json .vscode/launch.json
cp .vscode/tasks.example.json .vscode/tasks.json
```

**文件依赖关系：**
- `launch.json` - 定义调试配置（如何启动程序、断点等）
- `tasks.json` - 定义构建任务（如增量编译）
- **🚀 Debug Main Program** 配置的 `preLaunchTask` 依赖 `tasks.json` 中的 `dev-incremental` 任务

然后：
1. 用 VSCode 打开项目
2. 按 `F5` 或打开 **Run and Debug** 面板
3. 选择 **🚀 Debug Main Program** 配置即可开始调试

**调试配置说明：**

| 配置 | 说明 |
|------|------|
| **🚀 Debug Main Program** | 推荐。使用增量编译，首次完整编译，后续只在源码变化时重新编译 |
| **Debug Main Program (Source)** | 直接从源码调试，每次都会编译（无需 tasks.json） |

> 💡 **提示**：增量编译会将二进制输出到 `bin/bililive-dev`（或 `bililive-dev.exe`），
> 这个文件名跨平台统一，便于调试配置复用。

> 💡 **提示**：`launch.json` 和 `tasks.json` 都已被 gitignore 忽略，你可以自由修改而不会影响仓库。
> 模板更新时，可对比 `.example.json` 的变更手动合并。

详细的调试配置说明见 [test/README.md](test/README.md)。

### 仓库级 AI Skills

Claude Code 与 Codex 可使用仓库内的 Skills 辅助执行特定开发流程：

- [本地自动升级测试 Skill](.agents/skills/test-local-update/SKILL.md) — 启动 Mock 版本 API，提供本机二进制或已有升级包，并验证主程序、Launcher、容器或 NAS 的自动升级流程。

### 构建命令

项目支持两种构建方式：`go run ./build.go` 和 `make`。

| 功能 | go run 方式 | make 方式 |
|------|-------------|-----------|
| 查看帮助 | `go run ./build.go help` | `make help` |
| 开发构建 | `go run ./build.go dev` | `make dev` |
| 发布构建 | `go run ./build.go release` | `make build` |
| 构建前端 | `go run ./build.go build-web` | `make build-web` |
| 运行测试 | `go run ./build.go test` | `make test` |
| 代码生成 | `go run ./build.go generate` | `make generate` |
| 代码检查 | - | `make lint` |
| 清理产物 | - | `make clean` |
| E2E 测试 | - | `make test-e2e` |
| E2E 测试 (UI) | - | `make test-e2e-ui` |
| 查看测试报告 | - | `make show-report` |

```bash
# 示例：开发构建
go run ./build.go dev
# 或
make dev
```

### E2E 测试报告

运行 E2E 测试后，可以通过以下方式查看报告：

```bash
# 方式一：使用 Playwright 内置服务器（推荐，支持源码查看）
make show-report

# 方式二：启动在线报告服务器（适合团队分享，可从 GitHub 获取源码）
make serve-report COMMIT=0.8.0/dev
# 然后访问 http://localhost:9323
```

> 💡 **提示**: `serve-report` 会启动一个特殊的服务器，当本地源码不存在时，
> 会自动从 GitHub 获取对应 commit 的源码。这样可以在没有源码的机器上完整查看测试报告。

### 项目结构

```
bililive-go/
├── src/
│   ├── cmd/           # 主程序入口
│   │   ├── bililive/  # 主程序
│   │   └── launcher/  # 启动器（自动更新）
│   ├── configs/       # 配置管理
│   ├── live/          # 各平台直播解析
│   ├── pkg/           # 通用包
│   │   └── update/    # 自动更新模块
│   ├── recorders/     # 录制器实现
│   ├── servers/       # HTTP API
│   └── webapp/        # React 前端
├── test/              # 测试工具
├── tools/             # 开发工具依赖
├── config.yml         # 配置文件（用户创建）
└── build.go           # 构建脚本入口
```


## Wiki
[Wiki](https://github.com/bililive-go/bililive-go/wiki)

## API
[API doc](https://github.com/bililive-go/bililive-go/blob/master/docs/API.md)

## 参考
- [you-get](https://github.com/soimort/you-get)
- [ykdl](https://github.com/zhangn1985/ykdl)
- [youtube-dl](https://github.com/ytdl-org/youtube-dl)
