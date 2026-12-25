# 河北开放大学官网采集工具

工具每次接收一个时间范围（`--start`/`--end` 精确起止日期，或 `--year` 四位年份）和一个栏目或原文 URL。Skill 从对应学校的栏目清单读取入口，逐个调用工具。汇总时按入口保留结果，同一原文从两个不同入口采到就算两条。栏目换地址时，调用方直接传新 URL。工具优先按博达站群结构识别列表、分页、同站子栏目及正文，同时提供通用列表、分页和正文解析以适配省内各市级开放大学官网。

## 免安装运行

解压后在目录中选择对应的程序。程序已包含运行所需组件。采集需要能访问官网的网络。

## 批量采集模式（推荐）

直接读取 `references/columns/` 下的 Markdown 清单，按学校维度并发（默认 4 并发，同一学校内串行），自动落盘并生成 `summary.json`。

```sh
# 全部学校 + 指定新闻类型
./hebou-collector-macos-arm64 \
  --start 2026-07-01 --end 2026-12-31 \
  --columns-dir "../../references/columns" \
  --schools "全部" \
  --types "学校新闻,通知公告" \
  --out-dir "./output"

# 单校 + 指定栏目
./hebou-collector-macos-arm64 \
  --start 2026-07-01 --end 2026-12-31 \
  --columns-dir "../../references/columns" \
  --schools "06" \
  --columns "新闻动态,通知公告" \
  --out-dir "./output"
```

批量模式下每个 JSON 顶层自动写入 `school`、`news_type`、`column`，并在输出目录生成 `summary.json` 汇总。

## 单入口运行

Windows x64（PowerShell）

```powershell
.\hebou-collector-windows-x64.exe --start 2026-01-01 --end 2026-06-30 --column "省校新闻" --url "https://www.hebnetu.edu.cn/xwzx/sxxw.htm" --output "省校新闻.json"
```

macOS Apple 芯片（终端）

```sh
./hebou-collector-macos-arm64 --start 2026-01-01 --end 2026-06-30 --column "省校新闻" --url "https://www.hebnetu.edu.cn/xwzx/sxxw.htm" --output "省校新闻.json"
```

整年采集也兼容旧参数 `--year 2026`（等价于 `--start 2026-01-01 --end 2026-12-31`）。Intel Mac 使用 `hebou-collector-macos-x64`，参数相同。`--output` 可省略，省略时 JSON 写到标准输出。写入文件时，父目录须已存在。

Skill 调用时，`--column` 取栏目清单「可选栏目」列中的名称。例如采集学思开大时，`--column` 传「专题聚焦」，`--url` 传学思开大的网址。工具原样保存传入的栏目名称。旧命令仍可省略 `--column`，此时结果省略该字段。

## 结果字段

| 字段 | 内容 |
|---|---|
| `start_date`、`end_date`、`year`、`url` | 本次采集的起止日期（整年时同时包含 `year`）和入口 |
| `column` | 调用方传入的栏目名称，适用于该结果内的所有条目 |
| `status` | `complete` 表示入口及逐项检查没有记录到缺项，`partial` 表示有可访问页面但仍有缺项，`failed` 表示没有成功读取页面 |
| `pages_checked` | 成功读取的入口、子栏目和分页数量。直接传入原文时，该页也计数 |
| `articles` | 目标年份的条目。含原文 URL、标题、发布日期、日期来源、可读正文、正文图片链接（`images`）、附件链接和出现过的列表页 |
| `missing` | 采集缺项。`list` 为栏目或分页访问、识别失败。`article` 为目标年份条目的原文访问失败，或没有提取到正文文字、图片、附件链接。每项附 URL 和原因 |

从列表或原文取得发布日期后，才判断条目是否属于目标年份。取不到可靠发布日期的条目直接跳过。只以图片或 PDF 发布的条目，成功取得对应地址即完成采集。PDF 链接写入 `attachments`，包括正文里的 PDF 和列表直接指向的 PDF。直接访问原文链接失败时仍记缺项，已知的 PDF 链接也会保留。正文内的图片和附件链接以源页为准，工具通过普通 HTTP 采集页面。命令成功返回 JSON 后，用 `status` 和 `missing` 判断覆盖情况。

`images` 按正文里的出现顺序记录可用的 HTTP(S) 图片网址。同一网址在一篇正文中只记一次。图片文件继续由原站提供。
