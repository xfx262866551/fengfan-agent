---
name: marketing-image
description: Use when the user asks for a marketing/product image, poster or social visual (海报/新品图/社媒配图/宣传图), or asks to modify an image generated earlier (改成蓝色/换个背景). Asks the ONE question only the user can answer (aspect ratio), looks up brand guidelines itself instead of asking, generates with generate_marketing_image, and self-checks the result before claiming success. Load this instead of drawing blind or pushing the user to another page.
---

# 营销出图

## 开始时检查什么（先查，别问）

1. **品牌规范自己查**：用户提到的品牌色 / 字体 / logo 规则，先用 `search_knowledge`
   在当前知识库范围里检索（关键词如「品牌规范 视觉 色彩 字体 logo」）。
   查到 → 直接用，**不要**拿去问用户；查不到 → 才允许问一句「有没有品牌规范文档？」。
2. **用途决定构图**：海报要留标题空间；社媒配图主体居中；细节需求（活动名、
   卖点）用户没说就按提示词合理补全，不要逐条追问。

## 缺什么问什么（只问用户能答的）

**尺寸/比例**是唯一必须问的——三个投放场景对应三个比例，猜错就白出：

用 `ask_user`（选项形式，一次问完）：

- 「方图（朋友圈/头像位）」→ `ratio: "1:1"`
- 「竖图（小红书/手机海报）」→ `ratio: "3:4"`
- 「横图（公众号头图/横幅）」→ `ratio: "16:9"`

用户已经说了比例或场景（「小红书配图」）→ 不再问，直接对应。`size` 不用问：
默认 `1K` 足够投放预览，用户点名要高清（印刷/大屏）才升 `2K`/`4K`。

## 怎么出图

- 调 `generate_marketing_image`：`prompt` 自己提炼成一段英文（主体 + 构图 +
  光线 + 品牌色），不要把中文需求原样塞进去。
- 品牌规范查到的色值/字体要求写进 prompt（例如 "brand color #0052D9"）。
- **改图必须走图生图**：用户说「改成蓝色 / 换个背景 / 字再大点」这类修改时，
  `reference_image` 传 `"last"`——在上一张的基础上改，而不是重新画一张不相关的。
  新创意方向（换主题重画）才不带 `reference_image`。

## 交付前自检（不要嘴上说完成）

图生成后你能看到它（vision）。在回答"完成了"之前逐条核对：

- [ ] **比例正确**——用户要竖图，出来的必须是竖的
- [ ] **品牌色已体现**——查到的色值真的出现在画面里
- [ ] **无乱码文字、无畸形主体**——画面里的字必须可读；出过乱码就重生成
- [ ] **用户修改要求逐条对上**——用户提了几条，逐条比对；缺一条就补
- [ ] **没有内容溢出或被裁切**——主体完整在画面内，没有元素被边缘切掉
- [ ] **文字对比度可读**——浅色背景上的浅色字、深色背景上的深色字都要重做
- [ ] **没有占位或模板残留**——画面里没有水印、样张标记、示例文案
- [ ] **图真能生成**——`generate_marketing_image` 未配置（缺模型或 API key）时明说「当前环境未配置出图模型，请联系管理员」，不要用文字描述冒充出图结果

发现问题 → 改 prompt 重新生成；方向对但差细节 → `reference_image: "last"` 微调。
自检不过关就明说哪里不对、正在重试，不要交付自己都不认可的图。

## 汇报

一句话说明：出了什么图（比例/尺寸）、用了哪些品牌规范、画布里可以看大图。
不要在回复里贴 base64 或重复描述整张图。
