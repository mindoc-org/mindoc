const assert = require('node:assert/strict')
const path = require('node:path')
const { test } = require('node:test')
const { chromium } = require('playwright')

const assets = path.resolve(__dirname, '../../static')
const bundle = path.join(assets, 'table-editor/dist/index.js')
const markdown = [
  '# 项目',
  '',
  '| 名称 | 数量 | 说明 |',
  '| :--- | ---: | :---: |',
  '| 苹果 | 12 | 中文🍎 |',
  '| X | 3 | `a` |',
  '',
  '尾部'
].join('\n')

test('load the published bundle with the CodeMirror shipped by MinDoc', async t => {
  const browser = await chromium.launch()
  t.after(() => browser.close())
  const page = await browser.newPage()
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  await page.addScriptTag({ path: bundle })
  await page.addScriptTag({ path: path.join(assets, 'editor.md/lib/codemirror/codemirror.min.js') })
  await page.evaluate(() => {
    window.cm = CodeMirror(document.body)
    TableEditor.initTableEditor(cm)
    cm.focus()
  })

  const press = key => page.keyboard.press(key)
  const reset = () => page.evaluate(value => {
    cm.setValue(value)
    cm.clearHistory()
    cm.setCursor(4, 8)
  }, markdown)
  const state = () => page.evaluate(() => ({
    lines: cm.getValue().split('\n'),
    selection: cm.getSelection(),
    row: cm.getCursor().line,
    active: !!cm.getOption('extraKeys')
  }))

  await t.test('navigate, replace a cell and preserve text width and alignment', async () => {
    await reset()
    await press('Tab')
    assert.equal((await state()).selection, '中文🍎')
    await press('Shift+Tab')
    assert.equal((await state()).selection, '12')
    await page.keyboard.insertText('88')
    assert.equal((await state()).lines[4], '| 苹果 |   88 | 中文🍎 |')
    await press('Enter')
    assert.equal((await state()).selection, '3')
    await press('Control+Shift+ArrowUp')
    assert.equal((await state()).lines[3], '|:---- |:----:|:------:|')
  })

  await t.test('move rows and columns with their content', async () => {
    await reset()
    await press('Alt+Control+Shift+ArrowRight')
    const moved = await state()
    assert.equal(moved.lines[2], '| 名称 |  说明  | 数量 |')
    assert.equal(moved.lines[4], '| 苹果 | 中文🍎 |   12 |')
    await press('Alt+Control+Shift+ArrowDown')
    assert.equal((await state()).lines[5], moved.lines[4])
  })

  await t.test('insert and delete rows and columns using the plugin keymap', async () => {
    for (const [first, second, rowCount, cells] of [
      ['k', 'i', 5, ['', '']],
      ['k', 'j', 4, ['1', '', '2']],
      ['l', 'i', 3, ['3', '4']],
      ['l', 'j', 4, ['1']]
    ]) {
      await page.evaluate(() => {
        cm.setValue('| A | B |\n| --- | --- |\n| 1 | 2 |\n| 3 | 4 |')
        cm.setCursor(2, 6)
      })
      await press('Control+' + first)
      await press('Control+' + second)
      // CodeMirror clears the chord asynchronously before accepting text again.
      await page.waitForFunction(() => !cm.state.keySeq)
      const { lines } = await state()
      assert.equal(lines.length, rowCount)
      assert.deepEqual(lines[2].split('|').slice(1, -1).map(cell => cell.trim()), cells)
    }
  })

  await t.test('release table shortcuts outside the table and preserve undo', async () => {
    await reset()
    await press('Control+Enter')
    assert.equal((await state()).row, 6)
    assert.equal((await state()).active, false)
    await page.evaluate(() => cm.setCursor(7, 2))
    await press('Enter')
    await page.keyboard.insertText('正文')
    assert.equal((await state()).lines[8], '正文')
    await press('Control+z')
    assert.equal((await state()).lines.at(-1), '尾部')
    await press('Control+y')
    assert.equal((await state()).lines[8], '正文')
  })

  assert.deepEqual(errors, [])
})
