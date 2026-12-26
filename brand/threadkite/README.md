# ThreadKite · 纸鸢

- `threadkite-original.png` 为 guangpu_image 的 gpt-image-2 生成原图，透明背景。图形内部的提示符为白色，深蓝色字标建议配浅色背景。
- `threadkite-preview.png` 将原图放在纯白背景，便于在不同主题下预览。
- `mark-indigo.svg` 和 `mark-white.svg` 为依据原图重绘的矢量图标，提示符镂空。`mark.svg` 可内联到应用中，通过 currentColor 跟随文字颜色。
- `horizontal-*.svg` 和 `stacked-*.svg` 为横排与竖排组合。light 用于浅色背景，dark 用于深色背景，mono 可内联设置单色。字标已转为轮廓，无需加载字体。
- `app-icon.svg` 和 `app-*.png` 为应用图标，保留方形画布，由操作系统裁切。网站标签使用 `favicon.svg`，可随浏览器主题变色。`menu-template.svg` 是为小尺寸优化的单色版本。
- `index.html` 是本地预览页。主色为 #4741F2，浅色背景的字标为 #121426，深色背景的标志为 #A8A5FF。


Windows 可执行文件的图标来自 `ThreadKite.ico`。修改后在项目根目录运行 `scripts/windows-icons.sh`，需在 PATH 中提供 LLVM 的 `llvm-rc` 和 `llvm-cvtres`。将两份只含图标和产品信息的 `brand_windows_*.syso` 一起更新，正常编译无需 LLVM。
