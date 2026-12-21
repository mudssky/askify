# 图片与截图画框批注：拖拽框选、序号标注与结构化坐标回传 Agent

## 1. 背景与痛点

在审阅 AI 生成的 UI 截图、设计稿或改前/改后对比图时，目前虽然已经支持并排/卷帘对比和 Note 贴图，但指出具体细节问题仍需靠文字描述（如“右上角第二个按钮偏右了 4px”“列表第三行标题太挤”）。

- 人类描述位置费劲，容易出现指代不清；
- 编码 Agent 仅靠文字定位具体像素区域也容易理解偏差，导致反复返工。

## 2. 核心目标与能力范围

### Phase 1：框选标注 + 结构化坐标与合成图回传（MVP）

1. **零摩擦画框交互（复用于灯箱与对比台）**：
   - 在 `ImageLightboxModal`、单图预览与 `CompareStage` 中提供一键开启「画框批注」模式；
   - 鼠标在图片上拖拽绘制矩形框，自动按顺序生成编号徽章 `1 / 2 / 3...`；
   - 绘制完成即弹出紧凑输入框填写该区域的修改意见（支持 `Enter` 确认、拖拽调整位置/缩放、一键删除单个框）。
2. **双轨回传给 Agent（兼顾多模态模型与纯文本理解）**：
   - **结构化 JSON 坐标**：在 `Feedback` / `QuestionAnswer` 中新增可选 `annotations[]`（包含 `asset_ref`、`index`、归一化百分比坐标 `x/y/w/h` 与原图像素坐标、`comment`）；
   - **前端 Canvas 自动合成标注图（可选一键附带）**：在提交时利用浏览器 Canvas 将带红框与序号 `1/2/3` 的标注图导出为 PNG，走既有 `POST /api/blobs` 上传并挂入附件，让任何支持视觉输入的多模态 Agent 一眼看懂要改哪里。
3. **历史回看还原**：
   - 已提交的带框选标注条目，在历史记录中可叠加显示当时的框选层与逐条批注，方便复盘。

### Phase 2：高级标注与 HTML 原型联动（按需）

- 支持箭头/涂鸦高亮工具；
- 在 HTML 原型沙箱中提供「一键截当前视口并画框批注」（针对同源静态原型目录）。

## 3. 已确认决策

1. **自动附带 Canvas 合成标注图**：**默认开启（保留可取消勾选开关）**。提交时自动用浏览器 Canvas 合成带红框与序号 `1/2/3` 的 PNG 并走 `POST /api/blobs` 挂入附件，同时在回执中附带结构化 `annotations[]` JSON 坐标。
2. **多图编号策略**：**每张图各自从 `1` 开始编号**，结构化回执按 `asset_ref` 分组归属对应图片，避免跨图跳号造成理解困惑。
3. **推进方式**：先出可交互 HTML 原型（`docs/prototypes/prototype-o-image-annotations.html`）评审交互布局与手感，确认方案后再落地全栈实现。

## 4. Status

- 当前阶段：`completed`（2026-12-22 已完成全栈实现、单测/构建验证与线上验收并归档）。
- 核心实现：
  - 交互原型：`docs/prototypes/prototype-o-image-annotations.html`（已选定 **方案 A · 侧栏常驻批注 + 对比台复用**，触摸板 `PointerCapture` 60fps 零断触拖拽）；
  - 后端模型：`internal/core/annotation.go` / `annotation_test.go`（`AnnotationRect`、`AnnotationPixelRect`、`ImageAnnotation`、`NormalizeImageAnnotations` 每图独立 `1..N` 归一化与 `SubmitFeedback` 汇总）；
  - 前端交互：`web/src/components/ImageAnnotatorModal.tsx`、`web/src/lib/annotations.ts`（`synthesizeAnnotatedImageFile` 默认开启 Canvas 合成图上传 `/api/blobs`），并贯通灯箱、附件卡片、原型画框、`CompareStage` 对比台、`AskCard` 与历史只读回看；
  - 关联提交：`f49cb7d`、`87205d8`。
