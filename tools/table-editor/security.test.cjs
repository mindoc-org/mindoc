const { test } = require('node:test')
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const { chromium } = require('playwright')

const root = path.resolve(__dirname, '../..')
async function openPage(t, html, query = '') {
  const browser = await chromium.launch()
  const errors = []
  t.after(async () => {
    await browser.close()
    assert.deepEqual(errors, [])
  })
  const page = await browser.newPage()
  page.setDefaultTimeout(7000)
  page.on('pageerror', err => errors.push(err.message))
  await page.route('**/*', async route => {
    const url = new URL(route.request().url())
    if (url.origin !== 'https://mindoc.test') return route.abort()
    if (url.pathname === '/') return route.fulfill({ contentType: 'text/html; charset=utf-8', body: html })
    const file = path.join(root, url.pathname)
    if (!url.pathname.startsWith('/static/') || !fs.existsSync(file)) return route.abort()
    return route.fulfill({ path: file })
  })
  await page.goto('https://mindoc.test/' + query)
  return page
}

for (const script of ['bootstrap.js', 'bootstrap.min.js']) {
  test(script + ' resolves existing targets and keeps navigation working', async t => {
    const page = await openPage(t, `<!doctype html>
      <script src="/static/jquery/1.12.4/jquery.min.js"></script>
      <script src="/static/bootstrap/js/${script}"></script>
      <a id="fold" data-toggle="collapse" href="#section">section</a><div id="section" class="collapse">text</div>
      <div class="dropdown"><button data-toggle="dropdown">menu</button><ul class="dropdown-menu"></ul></div>
      <button data-toggle="modal" data-target="#dialog">open</button><div id="dialog" class="modal"><div class="modal-dialog"></div></div>
      <a id="slide" data-target="#gallery" data-slide="next">next</a>
      <div class="carousel" id="gallery" data-interval="false"><div class="carousel-inner"><div class="item active">A</div><div class="item">B</div></div></div>
      <ul class="nav nav-tabs"><li><a data-toggle="tab" href="#tab">tab</a></li></ul><div><div id="tab"></div></div>
      <div id="alert" class="alert in"><button data-dismiss="alert">close</button></div>`)
    assert.deepEqual(await page.evaluate(() => {
      $.support.transition = false
      const blocked = ['<div>', '#', '#bad name', 'other.html', '<span>'].every(s => !$(document).bsTarget(s).length)
      $('#fold').click()
      $('[data-toggle=dropdown]').click()
      const menu = $('.dropdown').hasClass('open')
      $('[data-toggle=modal]').click()
      const modal = $('#dialog').hasClass('in')
      $('#dialog').modal('hide')
      $('#slide').click()
      $('[data-toggle=tab]').click()
      $('[data-dismiss=alert]').click()
      return [blocked, $('#section').hasClass('in'), menu, modal, $('#gallery .active').text(), $('#tab').hasClass('active'), $('#alert').length]
    }), [true, true, true, true, 'B', true, 0])
  })
}

test('pending Markdown saves can switch documents without publishing a placeholder', async t => {
  const page = await openPage(t, `<!doctype html>
    <div id="editormd-tools"><a id="markdown-save" class="change"><i name="save"></i></a>
    <a id="publish"><i name="release"></i></a></div><div id="sidebar"></div>
    <script src="/static/jquery/1.12.4/jquery.min.js"></script>
    <script>
      window.Vue = function () {}
    </script>
    <script src="/static/jstree/3.3.4/jstree.min.js"></script>
    <script src="/static/js/editor.js"></script>
    <script>
    window.sourceText = 'draft'
      window.ready = false
      window.editormd = () => ({
        getMarkdown: () => sourceText,
        getPreviewedHTML: () => ready ? '<p>draft</p>' : editormd.pendingPreview,
        clear() { sourceText = '' },
        insertValue(value) { sourceText = value },
        setCursor() {}
      })
      editormd.fn = {}
      editormd.pendingPreview = '<!--mindoc:preview-pending-->'
      window.pushDocumentCategory = node => { documentCategory[node.id - 1] = node }
      window.pushVueLists = window.setLastSelectNode = () => {}
      window.lang = 'zh-CN'
      window.editURL = '/api/book/content/'
      window.documentCategory = [{id: 1, text: 'one', version: 5}, {id: 2, text: 'two', version: 1}]
      window.selectNode = documentCategory[0]
      window.book = {identify: 'book'}
      window.layer = {msg() {}, load() {}, close() {}}
      window.confirm = () => true
      window.jstree_save = () => {}
      window.releases = 0
      window.releaseBook = () => releases++
      $.fn.ajaxForm = function () { return this }
    </script>
    <script src="/static/js/markdown.js"></script>`)
  await page.waitForFunction(() => window.treeCatalog && typeof window.loadDocument === 'function', null, {timeout: 5000})
  assert.deepEqual(await page.evaluate(() => {
    const versions = []
    const docs = {1: { doc_id: 1, markdown: 'draft', version: 5 }, 2: { doc_id: 2, markdown: 'other', version: 1 }}
    $.get = url => $.Deferred().resolve({errcode: 0, data: docs[url.slice(-1)]})
    $.ajax = opts => {
      versions.push(opts.data.version)
      const doc = docs[opts.data.doc_id]
      doc.content = opts.data.html
      doc.version++
      opts.success({errcode: doc.content === editormd.pendingPreview ? 6012 : 0, data: doc})
    }
    $('#publish').click()
    const pending = [releases, $('#markdown-save').hasClass('change')]
    for (let i = 0; i < 3; i++) {
      if ($('#markdown-save').hasClass('change')) $('#markdown-save').trigger('click')
    }
    const select = id => {
      treeCatalog.deselect_all(true)
      treeCatalog.select_node(String(id))
    }
    select(2)
    const other = [selectNode.id, editor.getMarkdown()]
    select(1)
    $('#markdown-save').addClass('change')
    window.confirm = () => false
    $('#publish').click()
    const declined = [versions.length, $('#markdown-save').hasClass('change')]
    window.confirm = () => true
    window.releases = 0
    select(2)
    const switched = selectNode.id
    select(1)
    const beforeRetry = versions.slice()
    window.ready = true
    $('#publish').click()
    const result = [pending, other, declined, switched, beforeRetry, versions.slice(), docs[1].content, releases, $('#markdown-save').hasClass('change')]
    $('#markdown-save').addClass('change')
    const send = $.ajax
    $.ajax = opts => { window.sourceText = 'newer'; send(opts) }
    $('#publish').click()
    const later = [releases, $('#markdown-save').hasClass('change')]
    const interrupted = []
    for (const render of [true, false]) {
      window.ready = render
      $.ajax = opts => { window.sourceText += '!'; send(opts) }
      select(2)
      interrupted.push([treeCatalog.get_selected(), selectNode.id, sourceText, $('#markdown-save').hasClass('change')])
    }
    const rejected = {errcode: 6013, message: 'Project changed editor'}
    const retained = () => [treeCatalog.get_selected(), selectNode.id, sourceText]
    $.ajax = opts => opts.success(rejected)
    select(2)
    const blockedSave = retained()
    window.confirm = () => false
    $.get = () => $.Deferred().resolve(rejected)
    select(2)
    return [...result, ...later, interrupted, blockedSave, retained()]
  }), [[0, false], [2, 'other'], [1, true], 2, [5, 6], [5, 6, 7], '<p>draft</p>', 1, false, 1, true,
    [[['1'], 1, 'newer!', true], [['1'], 1, 'newer!!', true]],
    [['1'], 1, 'newer!!'], [['1'], 1, 'newer!!']])
})

test('HTML editor keeps the previous selection and buffer on a pending Markdown draft', async t => {
  const page = await openPage(t, `<!doctype html>
    <div id="sidebar"></div><div id="htmlEditor"></div>
    <script src="/static/jquery/1.12.4/jquery.min.js"></script>
    <script src="/static/jstree/3.3.4/jstree.min.js"></script>
    <script>
      window.lang = 'zh-CN'
      window.editURL = '/book/content/'
      window.documentCategory = [{id: 1, text: 'one'}, {id: 2, text: 'two'}]
      window.layer = {load() {}, close() {}, msg(text) { window.message = text }}
      window.Vue = function () {}
      $.fn.ajaxForm = function () { return this }
      window.wangEditor = function () {
        this.config = {languages: {en: {wangEditor: {menus: {title: {}}}}}}
        this.menus = {menuList: [{key: 'save', $elem: $('<div>')}]}
        this.$textContainerElem = {elems: [$('#htmlEditor')[0]]}
        this.txt = {clear() { $('#htmlEditor').empty() }, html(v) { return $('#htmlEditor').html(v) }}
        this.create = () => {}
      }
      window.loads = []
      $.get = (url, params) => {
        const id = Number(url.slice(-1))
        loads.push([id, params && params.rich_text])
        return $.Deferred().resolve(id === 2
          ? {errcode: 6013, message: 'Use Markdown'}
          : {errcode: 0, data: {doc_id: id, doc_name: 'one', content: '<p>original</p>', attach: []}})
      }
    </script>
    <script src="/static/js/editor.js"></script>
    <script src="/static/js/html-editor.js"></script>`)
  await page.waitForFunction(() => window.treeCatalog && window.selectNode, null, {timeout: 5000})
  assert.deepEqual(await page.evaluate(() => {
    $('#htmlEditor').text('local edit')
    treeCatalog.select_node('2')
    const state = () => [window.message, treeCatalog.get_selected(), selectNode.id, $('#htmlEditor').text()]
    const blocked = state()
    window.book = {identify: 'book'}
    window.toMarkdown = html => html
    window.confirm = () => true
    let rich
    $.ajax = opts => {
      rich = opts.data.rich_text
      opts.success({errcode: 6013, message: 'Pending save'})
    }
    editor.config.onchange()
    treeCatalog.deselect_all(true)
    treeCatalog.select_node('2')
    return [blocked, state(), loads, rich]
  }), [['Use Markdown', ['1'], 1, 'local edit'], ['Pending save', ['1'], 1, 'local edit'], [[1, 1], [2, 1]], 1])
})

test('Mergely limits colors and supports navigation and merge', async t => {
  const html = fs.readFileSync(path.join(root, 'views/document/compare.tpl'), 'utf8')
    .replace(/\{\{cdn(?:js|css) "([^"]+)"[^}]*}}/g, '$1')
    .replace('{{.HistoryContent}}', 'old text').replace('{{.Content}}', 'new text')
    .replace(/\{\{[^}]*}}/g, '')
  const page = await openPage(t, html, '?cb=abc&cg=123DEF&db=invalid%3B&ag=%3Cspan%3E')
  await page.waitForFunction(() => document.querySelector('#mergely-colors'))
  const css = await page.locator('#mergely-colors').textContent()
  assert.match(css, /#abc;/)
  assert.match(css, /#123DEF;/)
  assert.match(css, /#ff7f7f;/)
  assert.doesNotMatch(css, /invalid|span/)
  await page.waitForFunction(() => $('#mergely .mergely.a, #mergely .mergely.c, #mergely .mergely.d').length)
  assert.deepEqual(await page.evaluate(() => {
    const ed = $('#mergely')
    ed.mergely('scrollToDiff', 'next')
    ed.mergely('scrollToDiff', 'prev')
    const before = ed.mergely('get', 'rhs')
    ed.mergely('merge', 'rhs')
    return [before, ed.mergely('get', 'rhs')]
  }), ['new text', 'old text'])
})

test('Cherry and draw.io validate messages, import and export real diagrams', async t => {
  const page = await openPage(t, `<!doctype html>
    <link rel="stylesheet" href="/static/cherry/cherry-markdown.css"><div id="editor"></div>
    <script src="/static/cherry/cherry-markdown.js"></script>
    <script>
      window.cherry = new Cherry({ id: 'editor', value: 'test', drawioIframeUrl: '/static/cherry/drawio_demo.html?v=2',
        toolbars: {toolbar: ['drawIo']} })
      window.events = []
      addEventListener('message', e => events.push(e.data.eventName))
    </script>`)
  await page.getByText('draw.io', {exact: true}).first().click()
  const frame = page.frameLocator('iframe.cherry-dialog-iframe')
  await frame.locator('.geDiagramContainer').waitFor()
  await page.waitForFunction(() => events.includes('setData:success'))
  const send = async (value, expected) => {
    await page.evaluate(value => {
      events.length = 0
      document.querySelector('iframe.cherry-dialog-iframe').contentWindow.postMessage({eventName: 'setData', value}, location.origin)
    }, value)
    await page.waitForFunction(name => events.includes(name), expected)
  }
  const xml = '<mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>' +
    '<mxCell id="2" value="图形" vertex="1" parent="1"><mxGeometry x="20" y="20" width="80" height="40" as="geometry"/></mxCell></root></mxGraphModel>'
  await send(xml.replace('value="图形"', 'style="html=1" value="&lt;b&gt;图形&lt;/b&gt;"'), 'setData:success')
  const graphFrame = page.frames().find(f => f.url().includes('drawio_demo.html?v=2'))
  assert.deepEqual(await graphFrame.evaluate(() => {
    const graph = editorUIInstance.editor.graph
    const svg = graph.getSvg(null, 1, 0, false, false, true, true)
    return [svg.textContent.includes('图形'), svg.querySelectorAll('script,iframe,object').length]
  }), [true, 0])
  for (const invalid of ['<invalid/>', '<!DOCTYPE diagram>' + xml, '<mxGraphModel><root/></mxGraphModel>', '<mxGraphModel><root><mxCell/><mxCell/>' + '<a>'.repeat(130) + '</a>'.repeat(130) + '</root></mxGraphModel>']) {
    await send(invalid, 'setData:error')
  }
  const diagram = page.frames().find(f => f.url().includes('drawio_demo.html?v=2'))
  assert.deepEqual(await diagram.evaluate(() => {
    const graph = editorUIInstance.editor.graph
    const before = graph.getModel().getChildCount(graph.getDefaultParent())
    for (const [source, origin] of [[window, location.origin], [parent, 'https://other.invalid']]) {
      dispatchEvent(new MessageEvent('message', {source, origin, data: {eventName: 'setData', value: ''}}))
    }
    const a = document.createElement('a')
    const links = ['https://example.org/', '../docs', '#section', 'data:page/id,1', 'unknown:ignored'].map(link => {
      a.setAttribute('link', link)
      return graph.getLinkForCell({value: a})
    })
    return [before, graph.getModel().getChildCount(graph.getDefaultParent()), links,
      parseDiagram('x'.repeat(MAX_REQUEST_SIZE + 1)) === null]
  }), [1, 1, ['https://example.org/', '../docs', '#section', 'data:page/id,1', null], true])
  assert.equal(await page.locator('.cherry-dialog').isVisible(), false)
  await page.getByText('draw.io', {exact: true}).first().click()
  await page.waitForFunction(() => events.includes('setData:success'))
  await send(xml, 'setData:success')
  await page.evaluate(() => dispatchEvent(new MessageEvent('message', {
    source: window, origin: location.origin, data: {eventName: 'getData:success'}
  })))
  await page.locator('.cherry-dialog--sure').click()
  await page.waitForFunction(() => cherry.getMarkdown().includes('data-type=drawio'))
  assert.match(await page.evaluate(() => cherry.getMarkdown()), /data:image\/png;base64,/)
})

test('HTML import preserves link and picture boundaries, including quoted titles', async t => {
  const page = await openPage(t, '<script src="/static/turndown/turndown.js"></script><script src="/static/js/html-to-markdown.js"></script>')
  const md = await page.evaluate(() => new HtmlToMarkdownConverter().convertToMarkdown(
    '<a href="docs/中文 (a)\\b" title="a\\&quot;b">文档</a> <img src="a (b).png" alt="a]b">'))
  assert.equal(md, '[文档](docs/中文%20\\(a\\)%5Cb "a\\\\\\"b") ![a\\]b](a%20\\(b\\).png)')
})

test('Markdown destinations preserve existing escapes and encode literal backslashes', async t => {
  const page = await openPage(t, '<script src="/static/turndown/turndown.js"></script><script src="/static/js/html-to-markdown.js"></script>')
  const md = await page.evaluate(() => new HtmlToMarkdownConverter().convertToMarkdown(
    '<a href="a\\\\(b)%20c\\">link</a> <img alt="img" src="a\\(b)\\x.png">'))
  assert.equal(md, '[link](a%5C%5C\\(b\\)%20c%5C) ![img](a%5C\\(b\\)%5Cx.png)')
})

test('tooltips stay plain text, large code blocks keep the complete source', async t => {
  const page = await openPage(t, '<script src="/static/jquery/1.12.4/jquery.min.js"></script>' +
    '<script src="/static/bootstrap/js/bootstrap.min.js"></script><button data-toggle="tooltip" data-html="true" title="&lt;b&gt;正文&lt;/b&gt;">tip</button>' +
    '<script src="/static/js/main.js"></script><script src="/static/editor.md/lib/highlight/highlight.js"></script>')
  assert.deepEqual(await page.evaluate(() => {
    $('button').tooltip('show')
    const block = document.createElement('pre')
    block.className = 'language-javascript'
    block.textContent = 'var x = 1;'
    hljs.highlightBlock(block)
    const highlighted = !!block.querySelector('span')
    const source = 'var y = 2;'.repeat(12000)
    block.textContent = source
    hljs.highlightBlock(block)
    return [$('.tooltip-inner').text(), highlighted, block.childElementCount, block.textContent === source]
  }), ['<b>正文</b>', true, 0, true])
})

for (const file of ['wangEditor.js', 'wangEditor.min.js']) {
  test(file + ' pastes formatted text using the browser parser', async t => {
    const page = await openPage(t, '<div id="editor"></div><script src="/static/wangEditor/' + file + '"></script>')
    await page.evaluate(() => {
      const editor = window.editor = new wangEditor('#editor')
      editor.config.menus = ['bold','link']
      editor.config.printLog = false
      editor.create()
    })
    await page.locator('.w-e-text').click()
    assert.deepEqual(await page.evaluate(() => {
      const data = new DataTransfer()
      data.setData('text/html', '<p><strong>中文</strong><a href="https://example.org/" title="title">A &amp; B</a></p><p>' + '普通段落'.repeat(3000) + '</p>')
      data.setData('text/plain', '中文')
      const root = document.querySelector('.w-e-text')
      root.dispatchEvent(new ClipboardEvent('paste', {clipboardData:data, bubbles:true, cancelable:true}))
      return [root.querySelector('strong')?.textContent, root.querySelector('a')?.textContent,
        root.querySelector('a')?.getAttribute('title'), editor.txt.text().includes('普通段落'.repeat(3000))]
    }), ['中文', 'A & B', null, true])
  })
}

for (const file of ['wangEditor.js', 'wangEditor.min.js']) {
  test(file + ' pastes a clipboard image once and preserves formatted links', async t => {
    const page = await openPage(t, '<div id="editor"></div><script src="/static/wangEditor/' + file + '"></script>')
    await page.evaluate(() => {
      const editor = window.editor = new wangEditor('#editor')
      editor.config.menus = ['bold', 'link', 'image']
      editor.config.customAlert = message => { window.notice = message }
      editor.config.customUploadImg = (files, insert) => insert('/uploads/Local.png')
      editor.config.printLog = false
      editor.create()
    })
    const root = page.locator('.w-e-text')
    await root.click()
    const image = '<img src="https://img.example/x.png">'
    for (const html of [image, '<p>' + image + '</p>', '<div><a href="/docs">' + image + '</a></div>']) {
      await root.evaluate((el, html) => {
        editor.txt.clear()
        editor.selection.createRangeByElem(editor.$textElem.children().first(), true, true)
        editor.selection.restoreSelection()
        const data = new DataTransfer()
        data.setData('text/html', '<!--StartFragment-->' + html + '<!--EndFragment-->')
        data.items.add(new File(['test'], 'image.png', {type:'image/png'}))
        el.dispatchEvent(new ClipboardEvent('paste', {clipboardData:data, bubbles:true, cancelable:true}))
      }, html)
      await root.locator('img[src="/uploads/Local.png"]').waitFor({state:'attached'})
      assert.equal(await root.locator('img').count(), 1, html)
    }
    await root.evaluate(el => {
      editor.txt.html('<p>前缀 <strong>A &amp; B</strong> 后缀</p>')
      const range = document.createRange()
      range.selectNodeContents(el.querySelector('strong').firstChild)
      const sel = window.getSelection()
      sel.removeAllRanges()
      sel.addRange(range)
      editor.selection.saveRange()
    })
    await page.locator('.w-e-icon-link').first().click()
    const input = page.locator('input[id^="input-link"]')
    const button = page.locator('button[id^="btn-ok"]')
    await input.fill('ftp://files.example/test')
    await button.click()
    assert.ok(await page.evaluate(() => !!window.notice))
    assert.equal(await root.locator('a').count(), 0)
    await input.fill('https://docs.example/?a=1&b=2')
    await button.click()
    assert.equal(await root.locator('a').textContent(), 'A & B')
    assert.equal(await root.locator('strong').textContent(), 'A & B')
    assert.equal(await root.locator('a').getAttribute('href'), 'https://docs.example/?a=1&b=2')
    await root.click()
    await root.evaluate(el => {
      const data = new DataTransfer()
      data.setData('text/plain', 'ftp://files.example/test')
      el.dispatchEvent(new ClipboardEvent('paste', {clipboardData:data, bubbles:true, cancelable:true}))
    })
    assert.equal(await root.locator('a[href^="ftp:"]').count(), 0)
    assert.ok((await root.textContent()).includes('ftp://files.example/test'))
    await root.evaluate(el => {
      editor.txt.html('<p>first<br><img src="/uploads/pic.png" alt="pic" data-extra="remove">last</p>')
      const p = el.querySelector('p')
      const range = document.createRange()
      range.setStart(p.firstChild, 0)
      range.setEnd(p.lastChild, 4)
      const sel = window.getSelection()
      sel.removeAllRanges()
      sel.addRange(range)
      editor.selection.saveRange()
    })
    await page.locator('.w-e-icon-link').first().click()
    await input.fill('https://docs.example/inline')
    await button.click()
    assert.equal(await root.locator('a').textContent(), 'firstlast')
    assert.equal(await root.locator('a br').count(), 1)
    assert.equal(await root.locator('a img[src="/uploads/pic.png"][alt="pic"]:not([data-extra])').count(), 1)
    await root.evaluate(el => {
      const sel = getSelection()
      sel.collapse(el.querySelector('a').firstChild, 2)
      editor.selection.saveRange()
      editor.menus.changeActive()
    })
    await page.locator('.w-e-icon-link').first().click()
    await page.locator('button[id^="btn-del"]').click()
    assert.equal(await root.locator('a').count(), 0)
    assert.equal(await root.locator('p br + img[src="/uploads/pic.png"]').count(), 1)
    assert.equal(await root.textContent(), 'firstlast')


  })
}

test('import form sends the selected visibility and shows missing space in its own dialog', async t => {
  const tpl = fs.readFileSync(path.join(root, 'views/book/index.tpl'), 'utf8')
  const form = tpl.match(/<form [^>]*id="importBookDialogForm"[\s\S]+?<\/form>/)[0].replace(/{{.*?}}/g, '')
  const extra = tpl.match(/'uploadExtraData' : (function \(\) \{[\s\S]*?return book;\s*\})/)[1]
  const click = tpl.match(/\.on\("click","#btnImportBook",(function \(\) \{[\s\S]*?\})\).on\("fileuploaderror"/)[1].replace(/{{.*?}}/g, 'required')
  const page = await openPage(t, form +
    '<script src="/static/jquery/1.12.4/jquery.min.js"></script><script src="/static/bootstrap/js/bootstrap.min.js"></script>' +
    '<script src="/static/bootstrap/plugins/bootstrap-fileinput/4.4.7/js/fileinput.min.js"></script><script src="/static/js/main.js"></script>')
  await page.addScriptTag({content: "$('#import-book-upload').fileinput({uploadUrl:'/book/users/import',showPreview:false,uploadExtraData:" + extra +
    "}); $('#btnImportBook').on('click'," + click + ');'})
  await page.locator('#btnImportBook').click()
  assert.equal(await page.locator('#import-book-form-error-message').textContent(), 'required')
  assert.deepEqual(await page.evaluate(() => {
    const input = $('#import-book-upload').data('fileinput')
    const form = $('#importBookDialogForm')
    form.find('select').html('<option selected value="1">space</option>')
    return ['1','0'].map(value => {
      form.find('input[name="privately_owned"][value="' + value + '"]').prop('checked', true)
      input.formdata = new FormData()
      input._uploadExtra('first', 0)
      return input.formdata.get('privately_owned')
    })
  }), ['1', '0'])
})
