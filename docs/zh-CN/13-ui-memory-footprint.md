# Flutter UI 内存占用分析与定位

> 记录一次完整的排查过程：为什么 Windows 桌面端 UI 进程常驻约 1 GB 内存，以及最终定位到的原因、结论边界和后续优化方向。
> 结论一句话：**不是泄漏，也不是数据或图片，而是首页 `StageBackdrop` 的全屏离屏合成层在 Impeller/GLES 上的显存开销。**

## 1. 现象

Windows 桌面端 `meowflix_ui.exe` 冷启动后私有内存稳定在约 **1.0–1.1 GB**，远高于同类 Flutter 桌面应用的常见水位（200–400 MB）。

## 2. 先排除的三件事

排查内存问题时，有三件事必须先确认，否则后面所有对照实验都可能是无效的。

### 2.1 不是内存泄漏

70 秒内按固定间隔采样，私有内存平稳在 1089±3 MB，句柄数 806–810、线程数 34–37 均无增长。属于**稳态占用高**，不是逐帧或逐次操作累积。

### 2.2 不是 debug / JIT 开销

额外构建 release 版本对照，同样约 1.07 GB。与构建模式无关。

### 2.3 不是启动后加载累积

冷启动按 400 ms 采样，内存曲线如下：

```
  441ms   Private= 115MB
  888ms   Private= 268MB
 1308ms   Private= 330MB
 1725ms   Private= 888MB   ← 首帧渲染，一秒内跳 558MB
 2159ms   Private=1092MB
 之后 40 次采样全部 1089±3MB，零增长
```

1 GB 在**首帧绘制时**一次性分配完成，与后续浏览、滚动、数据加载无关。

## 3. 一个方法论陷阱：实例记录按目录解析

排查初期用「把配置指向不存在的 daemon 端口」来做「无数据」对照，得到的结论是「连不上 daemon 也占 1 GB」。**这个结论是错的。**

原因：UI 通过实例记录文件（`.meowflix-instance.json`）发现 daemon，而该文件是**按配置所在目录**解析的，不看配置文件名。只要副本配置还放在同一个目录下，改 `listen` 端口没有任何作用，进程依然连上了真实 daemon。

正确做法是把副本配置放到**独立目录**（目录内不能有 `.meowflix-instance.json`）。用隔离目录重测后，真正的空载（只显示连接页）是 **306 MB**。

> 复现「空载状态」时请用独立目录，否则测出来的仍然是有数据的首页。

## 4. 逐层做减法的结果

### 4.1 基线对比

| 场景 | 私有内存 |
|---|---|
| 空白 Flutter 应用（同尺寸 1280×800） | 366 MB |
| MeowFlix 真正空载（连接页） | 306 MB |
| MeowFlix 浏览页 | 317 MB |
| MeowFlix 设置页 | 318 MB |
| **MeowFlix 首页** | **1090 MB** |

只有首页超标，其余页面全部处于正常水位 —— 问题范围一下子缩到首页独有的那条渲染路径。

### 4.2 首页内部拆分

| 首页改动 | 私有内存 |
|---|---|
| 移除整个 `StageBackdrop` | **336 MB** |
| 只移除全屏高斯模糊 | 886 MB |
| 移除模糊 + 第一个 `ShaderMask` | 506 MB |
| 原始 | 1090 MB |

### 4.3 已排除的因素

每一项都做了 A/B 对照，全部否定：

| 假设 | 对照方式 | 结果 |
|---|---|---|
| 图片解码 / 图片缓存 | 禁用图片渲染，换成占位色块 | 无变化 ❌ |
| 中文字体（3×8 MB OTF） | 从构建产物中删除 3 个字体文件 | 无变化 ❌ |
| Mica / 透明窗口材质 | 强制关闭 mica | 无变化 ❌ |
| 窗口透明背景 | 改为不透明颜色 | 无变化 ❌ |
| Impeller 渲染后端 | `--enable-impeller=false` | 无变化 ❌ |
| 软件渲染 | `--enable-software-rendering` | 无变化，日志仍打印 Impeller ❌ |
| 原生 runner | 通读 `flutter_window.cpp`，仅模板 + 文件夹选择器 | 无大分配 ❌ |
| `RepaintBoundary` 缓存 | 包住 `StageBackdrop` | 仅降约 100 MB ❌ |

### 4.4 内存归因证据

以下数据共同指向「原生 / GPU 缓冲」，而不是 Dart 代码：

- **Dart 堆仅 124 MB**（VM Service `getMemoryUsage` 实测），进程却占 1086 MB
- **GPU 共享内存 774 MB**（空白应用仅 183 MB）
- 私有提交内存 1080 MB，其中 10 个 64–256 MB 的大块就占 679 MB，全部 `PAGE_READWRITE`
- 映射文件仅 93 MB，其中字体 55 MB
- 内存随窗口面积近似线性增长：960×600 → 651 MB，1280×800 → 1278 MB

## 5. 根因

`app/lib/core/widgets/stage_backdrop.dart` 中，**同一个全屏图层上叠加了三次离屏合成操作**：

1. `ImageFiltered` + `ImageFilter.blur`，sigma 取 `LumenMaterial.blurOverlay = 32.0`
2. `ShaderMask(dstIn)` —— 让清晰剧照在文案区下方溶解到模糊层
3. 第二个 `ShaderMask(dstIn)` —— 给文案遮罩做垂直淡出

`ImageFiltered` 和 `ShaderMask` 都会强制 Flutter 在**窗口分辨率**上创建一个独立离屏渲染目标。三个叠在一起，再算上 MSAA 与中间降采样纹理，在 Impeller 的 OpenGLES 后端上就产生了约 750 MB 的显存 / 系统共享内存占用。

这也是内存随窗口面积增长的直接原因：离屏目标尺寸等于窗口像素尺寸。

## 6. 优化方向（未验证）

> **重要：本节全部是推断，尚未验证。**
> 已实测的只有「删掉某一层能省多少」这个**上限值**；「保留视觉效果同时省掉这层」是另一件没有做过的事。
> 排查过程中未应用任何一条改动，当前代码已恢复原状，`flutter analyze` 无错误。

已知的测量上限：删掉全屏模糊省约 204 MB，再删掉一个 `ShaderMask` 又省约 380 MB，整个背景层删掉共省约 754 MB（1090 → 336 MB）。

按「推断收益 / 推断视觉损失」排序：

1. **合并第二个 `ShaderMask`**（推断收益最大）
   该层给一个渐变做垂直淡出。推断可以把淡出曲线折叠进渐变本身的 stop，省掉一个离屏层。
   *未验证点：折叠后的渐变在数学上是否等价、视觉是否有可见偏差。*

2. **降低模糊半径**
   `blurOverlay` 从 32 降到 16 左右，推断中间纹理尺寸与采样成本显著下降。
   *未验证点：16 是否够用、观感损失是否可接受、实际能省多少。*

3. **限制模糊区域**
   只模糊实际可见的顶部区域，用 `ClipRect` 裁剪。
   *未验证点：裁剪本身可能引入新的 `saveLayer`，净收益可能为负。*

4. **缓存离屏结果**
   包 `RepaintBoundary`，**这一条实测过，仅约 100 MB 收益**，优先级最低。

建议的验证顺序：先在真机上分别实现 1 和 2，各自单独测内存与截图对比，确认收益与观感后再组合。

### 6.1 已实现的方案：把离屏层烘焙成小图

2026-12-11 在 `perf/stage-backdrop-memory` 分支实现，改动集中在 `app/lib/core/widgets/stage_backdrop.dart`。这条路径不在上面的推断清单里，而是直接把窗口尺寸的离屏层从实时渲染树里移除：

- 用 `PictureRecorder` 把剧照按 360px 宽解码，模糊（sigma 按窗口宽度换算，保持屏幕上的等效模糊量），并把「顶部透明 → 55% 开始 → 78% 不透明」的 alpha 斜坡一起烘焙进结果；
- 把文案遮罩（水平画布渐变 × 垂直淡出）烘焙成 128×128 的小图；
- 运行时只画一张清晰的剧照 + 两张小图（`RawImage` 拉伸），不再创建任何窗口尺寸的 `ImageFiltered` / `ShaderMask` 层。

效果与原来一致：清晰剧照在 55% 之上，55–78% 溶解到模糊副本，左侧文案遮罩不变。视觉已用测试渲染截图核对（清晰/模糊分界、遮罩方向、alpha 斜坡均正常），**但内存收益尚未在真机上实测**。预期接近 §4.2 中「移除整个背景层」的 336 MB 水位——清晰剧照和渐变仍然保留，实际值可能略高。

## 7. 复现与测量方法

启动并测量单个实例的私有内存：

```powershell
$rel = 'd:\dev\MeowFlix\app\build\windows\x64\runner\Release'
$psi = [System.Diagnostics.ProcessStartInfo]::new("$rel\meowflix_ui.exe")
$psi.Arguments = '--config "d:\dev\MeowFlix\.local-run\meowflix.yaml"'
$psi.WorkingDirectory = $rel
$psi.UseShellExecute = $false
$p = [System.Diagnostics.Process]::Start($psi)
Start-Sleep -Seconds 12
$q = Get-Process -Id $p.Id
"Private={0}MB WS={1}MB" -f `
  [math]::Round($q.PrivateMemorySize64/1MB,1), `
  [math]::Round($q.WorkingSet64/1MB,1)
Stop-Process -Id $p.Id -Force
```

查看 GPU 共享内存归因：

```powershell
Get-Counter '\GPU Process Memory(*)\Shared Usage' |
  Select-Object -ExpandProperty CounterSamples |
  Where-Object { $_.CookedValue -gt 50MB } |
  Sort-Object CookedValue -Descending |
  Select-Object InstanceName, @{n='MB';e={[math]::Round($_.CookedValue/1MB,1)}}
```

## 8. 一句话备忘

> 判断 Flutter 桌面端内存问题时，先看 Dart 堆（VM Service）与进程私有内存的差值。差值巨大时不要往业务代码里找，直接怀疑离屏合成层（`ImageFiltered` / `ShaderMask` / `BackdropFilter`）与窗口像素尺寸。
