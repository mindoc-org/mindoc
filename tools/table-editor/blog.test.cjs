const assert = require('node:assert/strict')
const path = require('node:path')
const { test } = require('node:test')
const { chromium } = require('playwright')

for (const [script, legacy] of [['editormd.min.js', false], ['editormd.js', false], ['editormd.min.js', true]]) {
  test(`${script} ${legacy ? 'custom legacy' : 'current'} template preserves formulas and pending changes`, async t => {
    const browser = await chromium.launch()
    t.after(() => browser.close())
    const page = await browser.newPage()
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    const assets = path.resolve(__dirname, '../../static')
    await page.route('**/*', route => {
      const url = new URL(route.request().url())
      if (url.origin !== 'https://mindoc.test' || !url.pathname.startsWith('/docs/static/')) {
        return route.abort()
      }
      return route.fulfill({ path: path.join(assets, url.pathname.slice('/docs/static/'.length)) })
    })
    await page.setContent(`<!DOCTYPE html>
      <base href="https://mindoc.test/docs/static/">
      <link rel="stylesheet" href="editor.md/css/editormd.css">
      ${legacy ? '<script>window.katex = {js: "katex/katex", css: "katex/katex"}</script>' : `
        <link rel="stylesheet" href="katex/katex.min.css">
        <script defer src="katex/katex.min.js"></script>
        <script defer src="katex/contrib/auto-render.min.js"></script>`}
      <a id="markdown-save" class="disabled"></a>
      <div id="docEditor"><textarea>原文 $$a^2$$</textarea></div>
      <script>
        window.editormdLib = 'editor.md/lib/'
        window.uploadImage = function () {}
        window.Vue = function () {}
        window.layer = { load() {}, close() {}, msg() {} }
      </script>
      <script src="jquery/1.12.4/jquery.min.js"></script>
      <script src="editor.md/${script}"></script>
      <script src="js/editor.js"></script>
      <script src="js/blog.js"></script>
    `)
    await page.waitForFunction(() => window.editor?.cm)
    const preview = page.locator('.editormd-preview-container')
    await preview.locator('.katex').waitFor({ state: 'visible', timeout: 5000 })
    assert.equal(await page.locator('script[src*="katex/"]').count(), legacy ? 1 : 2)
    assert.equal(await preview.locator('annotation').textContent(), 'a^2')
    if (!legacy) assert.equal(await page.evaluate(() => typeof window.renderMathInElement), 'function')
    const dirty = () => page.locator('#markdown-save.change').count()
    assert.equal(await dirty(), 0)
    const markdown = '正文 **加粗** 和 $$x^2$$\n\n```math\ny=1\n```'
    await page.evaluate(text => editor.cm.setValue(text), markdown)
    await preview.locator('.katex-display .katex').waitFor({ state: 'visible', timeout: 5000 })
    assert.equal(await preview.locator('.katex').count(), 2)
    assert.deepEqual(await preview.locator('annotation').allTextContents(), ['x^2', 'y=1'])
    assert.equal(await preview.locator('strong').textContent(), '加粗')
    assert.equal(await page.evaluate(() => editor.getMarkdown()), markdown)
    await page.evaluate(() => {
      $.ajax = options => {
        options.beforeSend()
        window.saved = options.data
        options.success({ errcode: 0, data: { version: 10 } })
      }
      editor.cm.focus()
      editor.cm.setCursor(0, 0)
    })
    await page.keyboard.insertText('刚输入')
    assert.equal(await dirty(), 1)
    await page.keyboard.press('Control+s')
    assert.equal(await dirty(), 0)
    const saved = await page.evaluate(() => window.saved)
    assert.equal(saved.content, '刚输入' + markdown)
    assert.match(saved.htmlContent, /刚输入/)
    assert.match(saved.htmlContent, /class="katex"/)
    const hidden = await page.evaluate(() => {
      editor.unwatch()
      editor.cm.setValue('**关闭预览**')
      const changed = $('#markdown-save').hasClass('change')
      return [editor.getPreviewedHTML(), editor.settings.watch, changed]
    })
    assert.match(hidden[0], /<strong>关闭预览<\/strong>/)
    assert.equal(hidden[1], false)
    assert.equal(hidden[2], true)
    assert.deepEqual(errors, [])
  })
}
