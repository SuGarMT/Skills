# Skills

个人 AI 编码助手技能集合。

## Skills

| Skill | 描述 | 安装命令 |
|---|---|---|
| dbhub-util | 项目级 DBHub 数据库 MCP 配置（支持 Claude / Codex / Antigravity 环境自动识别与适配） | `npx skills add SuGarMT/Skills@dbhub-util` |
| git-skip | 本地开发配置文件 Git 跳过追踪 | `npx skills add SuGarMT/Skills@git-skip` |
| karpathy-guidelines | 整合 Karpathy AI 编码行为指南到 CLAUDE.md/AGENTS.md/GEMINI.md | `npx skills add SuGarMT/Skills@karpathy-guidelines` |
| frontend-slides | 零依赖富动画 HTML 演示文稿生成（支持 PPT/PPTX 转换） | `npx skills add SuGarMT/Skills@frontend-slides` |
| ppt-studio | 一站式 HTML 演示文稿工作台（大纲→讨论→主题→生成→审核） | `npx skills add SuGarMT/Skills@ppt-studio` |
| hebou-wangguan-xiaoqing | 按年份或起止日期采集、整理河北开放大学（省校及 11 所市校）官网新闻，生成本地交互式网观校情 HTML | `npx skills add SuGarMT/Skills@hebou-wangguan-xiaoqing` |
| product-image-editor | 修改产品原图并修复产品在不同背景/场景下的一致性问题 | `npx skills add SuGarMT/Skills@product-image-editor` |

## Gitee 对话安装

适用于 WorkBuddy 等支持对话安装、或国内网络访问 GitHub 不便的场景。直接复制下面对应 Skill 的提示词发给 AI 助手即可：

- **开放大学网观校情（`hebou-wangguan-xiaoqing`）**
  ```text
  请帮我从 Gitee 下载并安装「开放大学网观校情」Skill。下载整个 hebou-wangguan-xiaoqing 目录，保留原有目录结构和全部文件，安装后确认能识别 hebou-wangguan-xiaoqing。下载地址：https://gitee.com/SuGarMT/skills/tree/main/hebou-wangguan-xiaoqing
  ```
- **DBHub 数据库配置（`dbhub-util`）**
  ```text
  请帮我从 Gitee 下载并安装「DBHub 数据库配置」Skill。下载整个 dbhub-util 目录，保留原有目录结构和全部文件，安装后确认能识别 dbhub-util。下载地址：https://gitee.com/SuGarMT/skills/tree/main/dbhub-util
  ```
- **Git 跳过追踪（`git-skip`）**
  ```text
  请帮我从 Gitee 下载并安装「Git 跳过追踪」Skill。下载整个 git-skip 目录，保留原有目录结构和全部文件，安装后确认能识别 git-skip。下载地址：https://gitee.com/SuGarMT/skills/tree/main/git-skip
  ```
- **Karpathy 编码指南（`karpathy-guidelines`）**
  ```text
  请帮我从 Gitee 下载并安装「Karpathy 编码指南」Skill。下载整个 karpathy-guidelines 目录，保留原有目录结构和全部文件，安装后确认能识别 karpathy-guidelines。下载地址：https://gitee.com/SuGarMT/skills/tree/main/karpathy-guidelines
  ```
- **HTML 演示文稿生成（`frontend-slides`）**
  ```text
  请帮我从 Gitee 下载并安装「HTML 演示文稿生成」Skill。下载整个 frontend-slides 目录，保留原有目录结构和全部文件，安装后确认能识别 frontend-slides。下载地址：https://gitee.com/SuGarMT/skills/tree/main/frontend-slides
  ```
- **PPT Studio 工作台（`ppt-studio`）**
  ```text
  请帮我从 Gitee 下载并安装「PPT Studio 工作台」Skill。下载整个 ppt-studio 目录，保留原有目录结构和全部文件，安装后确认能识别 ppt-studio。下载地址：https://gitee.com/SuGarMT/skills/tree/main/ppt-studio
  ```
- **产品原图编辑（`product-image-editor`）**
  ```text
  请帮我从 Gitee 下载并安装「产品原图编辑」Skill。下载整个 product-image-editor 目录，保留原有目录结构和全部文件，安装后确认能识别 product-image-editor。下载地址：https://gitee.com/SuGarMT/skills/tree/main/product-image-editor
  ```

## CLI 速查

| 命令 | 用途 | 示例 |
|---|---|---|
| `add <pkg>` | 安装 skill | `skills add SuGarMT/Skills@karpathy-guidelines` |
| `remove [name]` | 删除 skill（无参数交互选择） | `skills remove web-design` |
| `list` / `ls` | 列出已装 skill | `skills ls -g`（全局）/ `skills ls --json` |
| `find [query]` | 搜索 skill | `skills find typescript` |
| `update [name]` | 更新 skill | `skills update -g`（仅全局） |
| `init [name]` | 初始化新 skill | `skills init my-skill` |

**常用选项**：`-g` 全局 · `-p` 项目 · `-a <agents>` 指定 agent · `-s <skills>` 指定 skill · `-y` 跳过确认 · `--all` 全选 · `--copy` 复制而非链接
