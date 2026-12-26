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
  - 使用 `WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE` + `UpdateLayeredWindow`，**透明、鼠标完全穿透、不抢焦点**；绑定窗口时通过 **Z 序锚定**紧贴目标窗口上方（同屏被其他窗口遮挡自动隐藏，双屏聚焦另一块屏幕依然可见），纯区域模式保持全局置顶。
  - 在 Windows 10 2004+ 上启用 `WDA_EXCLUDEFROMCAPTURE`，截图与自动监测时不会截到自己的译文层，实现**零闪烁无感替换**。
  - 非 Windows 平台自动回退至 Fyne 独立译文窗口。
- **OBS 式窗口绑定与无冻结选窗（Windows）**：
  - 可在**主页**下拉列表点开自动刷新并选中即绑定目标窗口（关闭目标窗口自动停止监测并解除绑定），使用 `PrintWindow(PW_RENDERFULLCONTENT)` 后台抓取窗口客户区（无遮挡全屏游戏及 `PrintWindow` 黑屏/失败窗口自动切至桌面 `BitBlt`，避免反复触发 DWM 闪烁；玩游戏建议使用**无边框全屏**或**窗口化**，传统独占全屏下系统会绕过 DWM 导致外部覆盖层闪屏），窗口移动/缩放时覆盖层与自动监测自动跟随。
  - 按 `Ctrl+Shift+O` 启动**无冻结全透明高亮选窗器**：不先全屏截图也不遮黑画面；**单击**高亮窗口直接绑定，**拖拽**可框选窗口内子区域（跟随窗口移动）或自由区域。
- **精简分层设置页（全自动保存）**：
  - 所有下拉、勾选切换立即自动保存，输入框在**点出（失焦）或按回车**时自动保存并即时生效（无须滚动到底部点保存）。
  - **基础设置**：集中提供快速预设、`Base URL`、`API Key`、**模型名称与拉取模型列表**、目标语言、显示模式及**思考模式**（默认「关闭思考（最快，推荐）」，按 Strata/vLLM、DeepSeek、阿里云百炼、OpenAI 与 Anthropic 自动适配对应参数）。
  - **高级设置**：完整保留多配置管理、协议类型、连通测试、本地气泡检测器开关与一键下载、**气泡外文字样式**、温度、Max Tokens、思考模式、上下文轮数、图片最大边长、补充提示词、覆盖层透明度/字体、自动监测间隔及全局热键（支持 `Ctrl/Shift/Alt/Win + A-Z/0-9/F1-F20/Space/Tab/Enter/Delete/方向键` 或单独 `F1-F20`，编辑期间自动暂缓触发全局热键并实时提示冲突或被占用状态）。
- **三种显示模式**：
  1. **画面原位替换 (`overlay_replace`)**：优先启用 **Set-of-Mark** 模式（通过 `models/detector_int8.onnx` [Apache-2.0, `ogkalu/comic-text-and-bubble-detector`, 43.8 MB] + `models/onnxruntime.dll` 在 CPU 上精准定框并绘制彩色编号，VLM 只需按编号输出译文无需猜坐标）；结合 **单次整图 SSE 流式逐气泡上屏**、智能墨迹收紧擦除与日漫竖排排版，未部署模型时自动回退纯 VLM 坐标模式。气泡内对白（`ClassTextBubble`）始终保持 100% 不透明底框；直接写在画面的无气泡文字（`ClassTextFree`）可在**高级设置 → 气泡外文字样式**中切换为：`半透明衬底 + 描边`（默认，兼顾原画保留与可读性）、`纯描边透明`、`跳过不覆盖` 或 `不透明底框`。
  2. **区域流式覆盖 (`overlay_subtitle`)**：适合游戏底部对话框/字幕，使用流式 SSE 增量刷新半透明圆角深色卡片，首字延迟最低。
  3. **独立译文窗口 (`window`)**：常规可滚动窗口，带复制译文与清空上下文按钮。
- **自动场景区分（漫画 / 游戏）与重点权重区域**：首次绑定窗口时自动抓取一帧低分辨率缩略图连同进程名、标题发送给 VLM，识别为**漫画模式**（严格整页翻页停稳检测；非全屏浏览器阅读时自动提取排除标签栏/地址栏/书签栏/侧边栏的正文**重点权重框 `focus_box`**，翻译与判稳均只看正文区，且当关闭漫画标签页落入下载页/新标签页/历史/设置/扩展等浏览器内部页时自动暂停翻译并隐藏覆盖层）或**游戏模式**（放宽背景粒子容差、无气泡时自动回退纯 VLM 兼容无框字幕，并由模型提取对话区**重点权重框 `focus_box`**，忽略框外飘樱花/下雪/云朵/Live2D 眨眼干扰；且支持**多布局自适应权重**——零额外 Token 自动记录最多 4 套界面布局，在标题菜单、正篇底部对话框、居中选项弹窗与整屏存档菜单间切换时会自动解锁全屏探测并学习或切回对应权重区，命中缓存时亦同步恢复）。也可在**主页 → 场景模式**手动切换或点击「重新识别」。
- **自动画面变化监测与画面缓存**：绑定窗口或选区后按 `Ctrl+Shift+A` 开启，通过 `64×64` 均值灰度签名（同时衡量 `MAD` 与局部变化占比，游戏模式下按权重框加权）识别翻页停稳与逐字打字机停顿，并对持续动态页面自动退避降频；内置 **64 屏轻量 LRU 译文缓存**（只存归一化坐标、`IsFreeText` 类别与文本，仅 ~300 KB 内存，按文本框区域严格防误命中），**仅自动监测会读取并命中缓存**（漫画回翻与二游主菜单往返可直接秒开；切换气泡外文字样式对缓存帧即时生效）；**手动触发（`Ctrl+Shift+T` / `Ctrl+Shift+P`）不会读取缓存，会强制重新调用模型翻译，并在成功后覆盖该画面的旧缓存**。保留最近 N 轮纯文本上下文记忆（过滤异常 JSON 与字数上限）。

## 默认快捷键

| 快捷键 | 功能 |
| :--- | :--- |
| `Ctrl+Shift+T` | 强制重新翻译当前绑定窗口 / 固定选区（跳过缓存读取，完成后覆盖旧缓存） |
| `Ctrl+Shift+O` | 启动透明选窗器（单击绑定窗口 / 拖拽框选子区域） |
| `Ctrl+Shift+P` | 自由选窗或框选并立即强制翻译（不弹出主窗口，跳过缓存读取，完成后覆盖旧缓存） |
| `Ctrl+Shift+H` | 隐藏 / 显示覆盖层 |
| `Ctrl+Shift+A` | 开启 / 关闭自动监测 |
| `Ctrl+Shift+Q` | 捕捉窗口或区域复制到剪贴板 |

## 运行与编译

需要系统支持 OpenGL（Fyne GUI 依赖）。

```bash
go build -o llmTranslator .
```

Windows 编译（在 Windows 环境下执行）：

```powershell
go build -ldflags "-H=windowsgui" -o llmTranslator.exe .
```
