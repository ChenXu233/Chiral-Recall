# 构建与发版

## 仓库分工

| 仓库 | 地址 | 角色 |
|------|------|------|
| **主仓库** | <https://cnb.cool/ChenXu233/Chiral-Recall> | 开发、CI、发版编译（主场） |
| 镜像仓库 | <https://github.com/ChenXu233/Chiral-Recall> | 被动同步 + 独立编译 |

日常提交推到 CNB 的 `master`。CNB 流水线跑完后，把 `master` 和 tag 推送到 GitHub；
GitHub Actions（[`.github/workflows/ci.yml`](../.github/workflows/ci.yml)）只做编译校验，
打 tag 时额外产出 GitHub Release 安装包（复用同一份 `.goreleaser.yaml`，平台矩阵与 CNB 侧一致）。

## 流水线（[.cnb.yml](../.cnb.yml)）

| 触发 | 动作 |
|------|------|
| `master` push | 前端构建 → 后端测试 → 后端编译 → 交叉编译抽查 → 同步到 GitHub |
| 其他分支 push | 前端构建 → 后端测试 → 后端编译（只校验） |
| `v*` tag push | 前端构建 → 后端测试 → **7 平台并行打包（矩阵）** → 汇总校验和 → 生成发行说明 → 创建 CNB Release → 上传发行附件 → 推送 Docker 镜像 → 同步到 GitHub（含 tag） |

## 版本矩阵

发版时每个目标是一个独立的并行 `job`，各自容器、各自日志，互不阻塞：

| 目标 | GOOS / GOARCH | 产物 |
|------|---------------|------|
| Linux amd64 | `linux` / `amd64` | `chiral-recall-linux-amd64.tar.gz` |
| Linux arm64 | `linux` / `arm64` | `chiral-recall-linux-arm64.tar.gz` |
| Linux armv7 | `linux` / `arm`（`GOARM=7`） | `chiral-recall-linux-armv7.tar.gz` |
| macOS Intel | `darwin` / `amd64` | `chiral-recall-darwin-amd64.tar.gz` |
| macOS Apple Silicon | `darwin` / `arm64` | `chiral-recall-darwin-arm64.tar.gz` |
| Windows amd64 | `windows` / `amd64` | `chiral-recall-windows-amd64.zip` |
| Windows arm64 | `windows` / `arm64` | `chiral-recall-windows-arm64.zip` |

另外产出 `checksums.txt`（sha256），作为 Release 附件一起上传。

Docker 镜像走 buildx 跨架构构建：`linux/amd64` + `linux/arm64`，
推到 `docker.cnb.cool/chenxu233/chiral-recall:<tag>` 与 `:latest`。

### 怎么加/减一个平台

只改 `.cnb.yml` 里「矩阵编译打包」的 `jobs`，同一份结构复制一段即可：

```yaml
        - name: 矩阵编译打包
          jobs:
            linux-amd64:
              name: linux/amd64
              image: golang:1.25-alpine
              env:
                GOOS: linux
                GOARCH: amd64
              script: sh scripts/package.sh
```

要点：

- `jobs` 下的 key 只是标识，`name` 才是日志里显示的名字
- 平台靠 `env` 里的 `GOOS` / `GOARCH` / `GOARM` 区分，不用写 `--platform` 也不用 QEMU
- 脚本本体在 [`scripts/package.sh`](../scripts/package.sh)，矩阵只负责传参数
- 发行说明的表由 [`scripts/release-notes.sh`](../scripts/release-notes.sh) 扫 `dist/` 生成，
  加减平台不用改它
- Windows 目标需要 `apk add --no-cache zip`（alpine 不带 zip），Linux/macOS 用自带 `tar`

## 发版步骤

```bash
git tag v0.2.0
git push origin v0.2.0        # 推 CNB 主仓库，触发发版流水线
```

CNB 跑完发版流水线后，tag 会被推送到 GitHub，GitHub 侧被动编译并生成 GitHub Release。

发版前建议先本地过一遍矩阵（2 核机器约 5 分钟）：

```bash
for t in "linux amd64" "linux arm64" "linux arm 7" "darwin amd64" "darwin arm64" \
         "windows amd64" "windows arm64"; do
  set -- $t
  GOOS=$1 GOARCH=$2 ${3:+GOARM=$3} VERSION=v0.0.0-test sh scripts/package.sh
done
sh scripts/checksums.sh
TAG=v0.0.0-test sh scripts/release-notes.sh
```

产物都在 `dist/`，发行说明在 `RELEASE_NOTES.md`。

## 页面上直接打 tag

不想敲命令的话，仓库 Tag 列表页有「自动生成 Tag」按钮，
配置见 [Tag 自动生成配置](https://docs.cnb.cool/zh/repo/settings-tag.md)：
在默认分支的 `.cnb/settings.yml` 里写

```yaml
tag:
  auto_tag:
    branch: master
```

点按钮时用 `master` 最新提交生成下一个版本号，生成的 tag 同样会触发上面的发版流水线。

## GitHub 同步凭据

「同步到 GitHub」使用密钥仓库里的凭据，已经接好：

- 密钥文件：<https://cnb.cool/ChenXu233/secrets/-/blob/main/github-sync.yml>
- 文件内容：

  ```yaml
  GITHUB_USERNAME: ChenXu233
  GITHUB_TOKEN: github_pat_xxxxxxxxxxxx
  ```

`.cnb.yml` 的两条流水线（`master` push、`v*` tag_push）都通过 `imports` 引用它：

```yaml
master:
  push:
    - imports: https://cnb.cool/ChenXu233/secrets/-/blob/main/github-sync.yml
      stages:
        - name: 同步到 GitHub
          if: '[ -n "$GITHUB_TOKEN" ]'
          image: tencentcom/git-sync
          settings:
            target_url: https://github.com/ChenXu233/Chiral-Recall.git
            auth_type: https
            username: ${GITHUB_USERNAME}
            password: ${GITHUB_TOKEN}
```

几点说明：

- token 权限：classic PAT 勾 `repo`，或 fine-grained PAT 给该仓库 `Contents: Read and write`
- 密钥文件若声明了 `allow_slugs`，需要包含 `ChenXu233/Chiral-Recall`
- 导入失败或凭据为空时，「同步到 GitHub」阶段会被 `if` 跳过，其余环节照常运行，
  此时只能在本地手动 `git push github master --tags` 补同步

## 本地开发与远程

```bash
git remote -v
# origin  https://cnb.cool/ChenXu233/Chiral-Recall      (主仓库，push/fetch)
# github  https://github.com/ChenXu233/Chiral-Recall     (镜像，仅手动补推)
```

推 CNB：

```bash
git push origin master
git push origin --tags
```

手动补推 GitHub（仅在 CNB 未配置 token 时使用）：

```bash
git push github master
git push github --tags
```

## 本地验证构建

```bash
# 前端 + 后端
make build

# 测试
make test

# 单平台发行包（等同矩阵里的一个 job）
GOOS=linux GOARCH=arm64 sh scripts/package.sh

# 容器镜像（等价于流水线里的 buildx 构建）
docker build -t chiral-recall:latest .

# 用 goreleaser 全量打包（需要本地安装 goreleaser，目标集合与矩阵一致）
goreleaser release --clean --skip=before --skip=publish
```
