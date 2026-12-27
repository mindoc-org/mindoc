const assert = require('node:assert/strict')
const path = require('node:path')
const { test } = require('node:test')
const { chromium } = require('playwright')

for (const [script, legacy, filter] of [
  ['editormd.min.js', false, 'normal'], ['editormd.js', false, 'normal'], ['editormd.min.js', true, 'normal'],
  ['editormd.js', false, 'delayed'], ['editormd.min.js', false, 'failed']
]) {
  test(`${script} ${legacy ? 'custom legacy' : 'current'} template with ${filter} filter preserves pending changes`, async t => {
    const browser = await chromium.launch()
    t.after(() => browser.close())
    const page = await browser.newPage()
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    const assets = path.resolve(__dirname, '../../static')
    let release
    const ready = new Promise(resolve => { release = resolve })
    await page.route('**/*', async route => {
      const url = new URL(route.request().url())
      if (url.pathname.endsWith('/xss.js')) {
        if (filter === 'failed') return route.abort()
        if (filter === 'delayed') await ready
      }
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
    `, { waitUntil: 'domcontentloaded' })
    await page.waitForFunction(() => window.editor?.cm)
    assert.equal(await page.evaluate(() => editor.cm.getOption('maxHighlightLength')), 4096)
    const preview = page.locator('.editormd-preview-container')
    if (filter !== 'normal') {
      await preview.locator('pre').waitFor({ timeout: 5000 })
      const raw = '<em>预览</em>\n\n原文 $$a^2$$'
      await page.evaluate(value => {
        editor.cm.setValue(value)
        $.ajax = options => {
          window.draft = options.data
          options.success({ errcode: 6012, message: 'draft', data: {version: 9, document_version: 11} })
        }
        editor.cm.focus()
      }, raw)
      await page.keyboard.press('Control+s')
      const draft = await page.evaluate(() => window.draft)
      assert.equal(draft.content, raw)
      assert.deepEqual(await page.evaluate(() => [window.blogVersion, window.documentVersion]), [9, 11])
      assert.equal(draft.htmlContent, '<!--mindoc:preview-pending-->')
      assert.equal(await preview.locator('em').count(), 0)
      assert.equal(await preview.locator('pre').textContent(), raw)
      assert.doesNotMatch(draft.htmlContent, /<em>/)
      if (filter === 'failed') {
        assert.deepEqual(errors, [])
        return
      }
      release()
      await preview.locator('em').waitFor({ timeout: 5000 })
      assert.equal(await page.evaluate(() => editor.getMarkdown()), raw)
      assert.equal(await page.locator('#markdown-save.change').count(), 1)
      await page.keyboard.press('Control+s')
      const retry = await page.evaluate(() => window.draft)
      assert.equal(retry.version, 9)
      assert.equal(retry.documentVersion, 11)
      assert.match(retry.htmlContent, /class="katex"/)
    }
    await preview.locator('.katex').waitFor({ state: 'visible', timeout: 5000 })
    assert.equal(await page.locator('script[src*="katex/"]').count(), legacy ? 1 : 2)
    assert.equal(await preview.locator('annotation').textContent(), 'a^2')
    if (!legacy) assert.equal(await page.evaluate(() => typeof window.renderMathInElement), 'function')
    const dirty = () => page.locator('#markdown-save.change').count()
    assert.equal(await dirty(), filter === 'delayed' ? 1 : 0)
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
