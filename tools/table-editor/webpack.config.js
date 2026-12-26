const path = require('node:path')

module.exports = {
  entry: './src/main.js',
  devtool: false,
  output: {
    path: path.resolve(__dirname, '../../static/table-editor/dist'),
    filename: 'index.js',
    library: { name: 'TableEditor', type: 'umd', umdNamedDefine: true },
    globalObject: "typeof self !== 'undefined' ? self : this"
  }
}
