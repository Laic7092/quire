# 滚动模式的绘制链路

滚动阅读怎么画、为什么这么画、以及为什么其他做法都删了。

## 一句话

**一帧 = 一次纹理采样。** 列在帧外烤成 2 屏高的条带（`stripworker.go`），帧里对每张
可见条带发一个 `ImageRegion`，`src.Y` 就是内容偏移。帧的成本与屏幕上有多少字、书有多长
无关，只与「移动了多少像素」有关——而那一步是硬件做的。

## 一帧的路径

```
wheel → glideBy/scrollNow → stepScroll（每帧） → scrollY → body.Repaint
  syncStrips(key)    布局/列宽/条带高/fade/纸色 变了就丢全部条带
  pumpStrips()       收烘焙线程交回来的像素（不等待）
  对每张可见条带：
      有 → blitStrip()   1 个 image 图元，src.Y = 设备像素行
      无 → drawBand()    重放这条带子的显示列表（~0.2 ms），并 askStrip()
  trimStrips()       留下视口两侧各一张
```

`key` = 布局指针 + 比例 + 列宽 + 条带高 + fade + 纸色。任何一项变了，整批条带作废——
因为像素里烤的就是它们。

烘焙线程（`stripworker.go`）用**一个**复用的离屏 `ui.Tester`，把一条带子的显示列表按
屏幕比例画进去，`copyOf` 拷出像素后交给帧。`jobs` 容量 3（视口两张 + 前方一张），
`done` 容量 4。条带没到时帧不等它，退回重放。

## 滚动的手感：常数照抄系统

手感不是自己调的，是 UIScrollView / AppKit 的常数（`scrollmotion.go`），因为「像系统」
就是把那些数抄对：

| | 常数 | 出处 |
|---|---|---|
| 滚轮一格 | 150 ms 三次缓出，叠在上一格的剩余上 | mygo `wheel.go` / 浏览器 |
| 触控板 | 精确 DIP，当帧落地，中途打断其它运动 | 同上 |
| 抛出 | `0.998^(t/ms)` 衰减，`< 20 DIP/s` 停 | UIScrollView.normal |
| 越界橡皮筋 | `(1 - 1/(d·0.55/dim + 1))·dim` | UIKit |
| 回弹 | 临界阻尼弹簧 `ω = 14.14 rad/s` | UIScrollView bounce |
| 拖动起手 | 8 DIP slop，100 ms press delay | UIKit / Android |

位移仍是 `scrollY` 一个数，越界那点另记在 `motion.over`：面板、store、选区读的永远是
夹在书里的 `scrollY`，只有绘制读 `scrollShown()`。所以「滚过头」不会写进阅读位置。

一帧的成本没变：运动是每帧几行浮点，绘制仍是「一次采样、0 个字形」
（`BenchmarkScrollStripFrame` 115 µs / 0 glyphs，与没有运动时相同）。

## 为什么是条带，不是瓦片，也不是「更细的 damage」

滚动是**整块内容平移**，damage 天然覆盖全视口。所以：

- `Reused`/`Moved`/damage 这三条粒度通路对文字列没用：它们省的是「没变的子树」的重绘，
  而滚动里全都变了位置。实测 `Moved=0`，`Painted≈6/帧`，与滚动距离无关。
- 一个 `Draw` 回调把整页包成**一个不透明节点**，mygo 看不到里面，连上面那点粒度也用不上。
- 真正让每帧 O(1) 的只有一件事：**像素已经烤好，帧里只改采样偏移**。这正是
  `CALayer.contentsRect` / `UIScrollView` 的做法，也是 `Painter.ImageRegion` 的用途
  （`src` 是位图里的像素矩形，浮点，可连续移动）。

条带比瓦片好在：

| | 瓦片（已删） | 条带 |
|---|---|---|
| 帧里图元 | 每 512 DIP 一张 | 每 2 屏一张（通常 1–2 个） |
| 上传 | 每屏一次 ~8.5 MB | 每 2–3 屏一次 |
| 滚动中的内容 | 显示列表↔位图来回切，条带边界 snapping | 不变，只有 `src` 位移 |
| 缓存记账 | `asked`/`tick`/`at` + LRU 预算 | 视口 ±1，共 3 张 |
| 预热 | 需要 `WarmTile` 提前栅格化字形 | 不需要：烘焙本来就在帧外 |

## 量到的（Ryzen 5800H，1180×800，tester 内，不含 GPU present）

| | 每帧 | 交给 painter 的字形 |
|---|---|---|
| 退回重放（条带没到） | 211 µs | 716 |
| 条带有像素 | **107 µs** | **0** |

tester 里剩下的 107 µs 是 app 自己的 `a.frame()`（读状态、settle、flushState）和
mygo 的 scene 比对，**与书的内容无关**。真机上剩下的只有一次 1 个 quad 的 present（受
刷新率封顶）。之前的实机日志：`paint 0.2 ms + present ~8.9 ms` 是在等屏幕刷新——那是
墙，不是我们的活。

一条带在 3× 手机上约 1170×5064×4 ≈ 14 MB，烤一次约 50 ms（两屏文字），缓存留 3 张
≈ 42 MB。预取策略只有一条：视口覆盖的条带都到齐了，就向烘焙线程要滚动方向上的下一张；
1000 DIP/s 下一条能撑 1.7 s。

## 字形图集（`internal/reader/glyph_atlas.go`）

- key = (面, gid, 字号量化 0.5 px, DPR, 亚像素相位 x/y 各 1/4 px)。
- 值 = `layx-raster` 的 `Coverage` 栅格化出的 8 位覆盖率，存成白 + alpha 的 `ui.Bitmap`：
  颜色跟 run 的 `Tint` 走，换纸、改 fade 都不重建图集。
- 每层 1024×512，shelf packing，字形裁到墨迹包围盒。上限按窗口算，按层 LRU。
- 冷栅格约 3.2 µs/字形。**这一份开销现在只落在烘焙线程上**，帧里不出现。

墨色修正（`raster.Tone`）仍与 `PageRenderer` 共用一张表：条带里的字和分页里的字是同一套
覆盖率。

## 烤一条带为什么没有接缝

行属于「顶边所在的 tile」，墨迹会越界。带子按内容坐标切，tile 按自己的坐标整块画、
自下而上：上边那块最后画，它的墨迹落在下面那块的纸上。两块带子拼起来与一整块更长的带子
**逐字节相同**（`TestStripsStackWithoutASeam`）。

条带先铺一层纸色，所以整条是 opaque 的：不会露出相邻条带，也不需要透明留边。

## 只有重绘的帧、整像素

- 列位置吸附**整设备像素**（`snapDevices`/`roundDevices`），条带也切在同一网格上，
  所以 `src.Y` 是整数：纯采样，不重采样、不糊。
- 换纸、调字号、换列宽、换比例 → `key` 变 → 丢全部条带（一次三张，帧外重烤）。
- 条带到货会 `services.Invalidate()`：下一帧才画它，本帧已经画完了。

## 设置

设置 → 显示细节里已经没有「瓦片绘制」（工作线程 / GPU）这一项：烘焙只有一条路。
回滚/AB：`QUIRE_BAKE=0` 让帧永远走显示列表重放（UI 测试就这样跑，因为烘焙线程会开自己的
离屏窗口，与测试窗口抢进程级的 signal graph）。

## 复现

```sh
go test -run XXX -bench 'BenchmarkScrollFrame|BenchmarkScrollStripFrame' -benchtime 3s .
go test -run 'TestScrollShowsABakedStrip|TestStripsStackWithoutASeam|TestBakeStripCoversItsBand' -v .
go test -run XXX -bench 'BenchmarkScrollViewportPaint' -benchtime 3s ./internal/reader/
```

`BenchmarkScrollFrame` 是「条带没到」的下限，`BenchmarkScrollStripFrame` 是正常一帧；
报告里的 `glyphs/frame` 就是帧里还画不画字。

实机日志（`perf.go`），下面是它现在的形状（`present` 仍受刷新率封顶，那是墙）：

```sh
LAYX_PERF=1 go run . book.epub
LAYX_CPU_PROFILE=/tmp/layx.cpu LAYX_PERF=1 go run . book.epub
```

```
[17:42:05] 118 frames in 2.0 s (59 fps, scrolling)
    cost    build    0.1/   0.2/   0.4 ms   paint    0.0/   0.1/   0.2 ms   (p50/p95/max)
    gaps    16.7/16.7/16.7 ms   (p50/p95/max; a gap of two budgets is a lost frame)
    glyphs  0.0 uploads a frame, 0 rasterized, 98.7% came from the atlas
    memory  12 KB allocated a frame, 0 GC cycles
```

- `cost` 是 app 自己的活（`build` 每帧的 pass、`paint` 是它的 draw 回调）。
- `a strip was baked in X ms off the frame` 是烘焙的代价：它在这条时间轴上，但不在帧里。
- 慢帧（超过 `LAYX_PERF_SLOW`，默认 8 ms）单独一行，带字形与内存。

## 还没做完的

- **iOS 上烤一条带要多久**：老版本量到「每瓦片新建 canvas」20–34 ms，怀疑是纹理分配或
  GPU 同步，不是我们的代码。条带 + 复用离屏窗口后要重新量；仍要 20 ms 的话，下一步是
  把条带烤进复用的 `ui.Canvas`（GPU render-to-texture），像素连显存都不出。
- 条带边界上的**选区/搜索高亮**仍是每帧几个 quad（`drawScrollMarks`）：O(标注数)，
  与文字量无关，先留着。
- `a.frame()` 仍然是每帧一次（在书里 `OnFrame` 返回 true）：这一层是 app 的状态读取，
  不是滚动的内容成本。要再省就得把状态改成信号，属于另一件事。
