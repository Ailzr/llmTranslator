# llmTranslator v2

基于 Go + Fyne 的纯多模态大模型（VLM）无感截屏翻译工具，专为**看漫画**与**玩游戏**场景设计。

> 旧版 OCR + Ollama 版本已存档于 Git Tag：`v1-ocr`（如需回退可 `git checkout v1-ocr`）。

## 主要特性

- **纯多模态直译，零 OCR 依赖**：截图直接在内存中编码（小图 PNG、大图 JPEG 并按最长边等比缩放）发送给视觉模型，不再落地临时图片文件，也不再需要本地 OCR 服务。
- **双协议通用适配**：内置 **OpenAI 兼容（`/chat/completions`）** 与 **Anthropic 兼容（`/v1/messages`）** 两套协议客户端，支持 SSE 流式输出、自动过滤 `<think>...</think>` 与 `reasoning_content` / `thinking` 推理片段，并支持**多 Profile 预设管理**：
  - **Strata 本地（OpenAI）**：`http://127.0.0.1:8080/v1`（例如运行 `Qwen4-35B-A3B` 等原生多模态模型，API Key 可留空）
  - **DeepSeek 官方（OpenAI / Anthropic）**：`https://api.deepseek.com` / `https://api.deepseek.com/anthropic`（视觉翻译建议使用 `deepseek-flash`）
  - **阿里云百炼（OpenAI / Anthropic）**：`https://dashscope.aliyuncs.com/compatible-mode/v1` / `https://dashscope.aliyuncs.com/apps/anthropic`（地域需与 API Key 匹配，如新加坡使用 `dashscope-intl.aliyuncs.com`）
  - **自定义 OpenAI / Anthropic 兼容接口**
- **无感原位覆盖层（Windows 原生 Win32）**：
  - 使用 `WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE` + `UpdateLayeredWindow`，**置顶、透明、鼠标完全穿透、不抢焦点**。
  - 在 Windows 10 2004+ 上启用 `WDA_EXCLUDEFROMCAPTURE`，截图与自动监测时不会截到自己的译文层，实现**零闪烁无感替换**。
  - 非 Windows 平台自动回退至 Fyne 独立译文窗口。
- **三种显示模式**：
  1. **画面原位替换 (`overlay_replace`)**：让 VLM 输出气泡/文本框归一化坐标 `[0..1000]` 与译文 JSON，采样原图边框色（漫画白底深字 / 游戏深底浅字）原位覆盖绘制；狭长日漫竖排气泡会自动适度横向拓宽；模型返回非 JSON 时自动回退到字幕卡片。
  2. **区域流式覆盖 (`overlay_subtitle`)**：适合游戏底部对话框/字幕，使用流式 SSE 增量刷新半透明圆角深色卡片，首字延迟最低。
  3. **独立译文窗口 (`window`)**：常规可滚动窗口，带复制译文与清空上下文按钮。
- **自动画面变化监测**：固定选区后按 `Ctrl+Shift+A` 开启，通过 `32×32` 灰度签名与稳定防抖自动识别翻页/新对话并取消过期请求；保留最近 N 轮纯文本上下文记忆（不重复上传历史图片），提升人名、代词与语气连贯性。

## 默认快捷键

| 快捷键 | 功能 |
| :--- | :--- |
| `Ctrl+Shift+T` | 翻译固定选区 |
| `Ctrl+Shift+O` | 框选并保存固定选区 |
| `Ctrl+Shift+P` | 自由框选并立即翻译（不弹出主窗口） |
| `Ctrl+Shift+H` | 隐藏 / 显示覆盖层 |
| `Ctrl+Shift+A` | 开启 / 关闭固定选区自动监测 |
| `Ctrl+Shift+Q` | 截图复制到剪贴板 |

## 运行与编译

需要系统支持 OpenGL（Fyne GUI 依赖）。

```bash
go build -o llmTranslator .
```

Windows 编译（在 Windows 环境下执行）：

```powershell
go build -ldflags "-H=windowsgui" -o llmTranslator.exe .
```

## Contributors

- [Ailzr](https://github.com/Ailzr) — 项目作者与维护者
- Antigravity — 参与 v1 Bug 修复、v2 纯多模态 LLM 双协议重构与无感覆盖层实现

