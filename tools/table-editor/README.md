# Markdown 表格编辑器

在本目录使用 Node.js 24 运行以下命令。MinDoc 直接加载仓库中的 `static/table-editor/dist/index.js`，部署时无需安装 Node.js。

```sh
npm ci --ignore-scripts
npm audit
npm run build
npx --no-install playwright install --only-shell chromium
npm test
```

调试时可用 `npm run build:debug` 生成未压缩的文件。提交前运行 `npm run build` 恢复生产版本，并将生成文件与源码一起提交。

测试使用 Editor.md 随附的 CodeMirror。页面加载 CodeMirror 后，通过 `TableEditor.initTableEditor(editor.cm)` 绑定表格快捷键。更新表格内核或字符宽度库时，请同步核对发布目录中的第三方许可。

`npm test` 还会在 Chromium 中加载博客编辑器及仓库自带的 KaTeX 资源，检查行内公式、独立公式、普通格式和 Markdown 原文。
