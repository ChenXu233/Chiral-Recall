# 构建与发版

## 仓库分工

| 仓库 | 地址 | 角色 |
|------|------|------|
| **主仓库** | <https://cnb.cool/ChenXu233/Chiral-Recall> | 开发、CI、发版编译（主场） |
| 镜像仓库 | <https://github.com/ChenXu233/Chiral-Recall> | 被动同步 + 独立编译 |

日常提交推到 CNB 的 `master`。CNB 流水线跑完后，把 `master` 和 tag 推送到 GitHub；
GitHub Actions（[`.github/workflows/ci.yml`](../.github/workflows/ci.yml)）只做编译校验，
打 tag 时额外产出 GitHub Release 安装包。

## 流水线（[.cnb.yml](../.cnb.yml)）

| 触发 | 动作 |
|------|------|
| `master` push | 前端构建 → 后端测试 → 同步到 GitHub |
| 其他分支 push | 前端构建 → 后端测试（只校验） |
| `v*` tag push | 前端构建 → 后端测试 → GoReleaser 打包 → 创建 CNB Release → 上传发行附件 → 构建并推送 Docker 镜像 → 同步到 GitHub（含 tag） |

产物：

- **安装包**：`chiral-recall-{os}-{arch}.tar.gz` / `windows-amd64.zip` + `checksums.txt`，作为 CNB Release 附件
- **镜像**：`docker.cnb.cool/chenxu233/chiral-recall:<tag>` 与 `:latest`（linux/amd64 + linux/arm64）

## 发版步骤

```bash
git tag v0.2.0
git push origin v0.2.0        # 推 CNB 主仓库，触发发版流水线
```

CNB 跑完发版流水线后，tag 会被推送到 GitHub，GitHub 侧被动编译并生成 GitHub Release。

## 需要配置的密钥

「同步到 GitHub」阶段需要 `GITHUB_TOKEN`：一个对 GitHub 仓库有写权限的 token
（classic PAT 勾 `repo`，或 fine-grained PAT 给该仓库 `Contents: Read and write`）。

**未配置时该阶段会被 `if` 跳过**，其余环节（构建、测试、发版、镜像）照常运行；
此时只能在本地手动 `git push github master --tags` 补同步。

### 方式 A：密钥仓库（推荐）

1. 在 CNB 创建一个**密钥仓库**，例如 `ChenXu233/chiral-recall-secrets`
2. 新建文件 `github.yml`：

   ```yaml
   GITHUB_TOKEN: ghp_xxxxxxxxxxxxxxxx
   allow_slugs:
     - ChenXu233/Chiral-Recall
   ```

3. 在 `.cnb.yml` 中给对应 pipeline 加 `imports`（与 `stages` 同级），例如：

   ```yaml
   master:
     push:
       - imports: https://cnb.cool/ChenXu233/chiral-recall-secrets/-/blob/main/github.yml
         stages:
           - name: 前端构建
             ...
   ```

   `v*` 的 tag 流水线同样加一行即可。

### 方式 B：仓库环境变量

若 CNB 仓库设置里提供仓库级环境变量，直接新增 `GITHUB_TOKEN`（勾选密钥/敏感），
无需改 `.cnb.yml`。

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

# 容器镜像（等价于流水线里的 buildx 构建）
docker build -t chiral-recall:latest .

# 等价于 CNB 发版产物的打包（需要本地安装 goreleaser）
goreleaser release --clean --skip=before --skip=publish
```
