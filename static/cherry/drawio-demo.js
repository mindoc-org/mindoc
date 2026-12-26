// Extends EditorUi to update I/O action states based on availability of backend
(function () {
  var editorUiInit = EditorUi.prototype.init;

  EditorUi.prototype.init = function () {
    editorUiInit.apply(this, arguments);
  };

  // Adds required resources (disables loading of fallback properties, this can only
  // be used if we know that all keys are defined in the language specific file)
  mxResources.loadDefaultBundle = false;
  var bundle = mxResources.getDefaultBundle(mxLanguage);

  // Fixes possible asynchronous requests
  mxUtils.getAll([bundle, '/static/cherry/drawio_demo/default.xml'], function (xhr) {
    // Adds bundle text to resources
    mxResources.parse(xhr[0].getText());

    // Configures the default graph theme
    var themes = new Object();
    themes[Graph.prototype.defaultThemeName] = xhr[1].getDocumentElement();

    // Main
    window.editorUIInstance = new EditorUi(new Editor(false, themes));

    try {
      addPostMessageListener(editorUIInstance.editor);
    } catch (error) {
      console.log(error);
    }
    window.parent.postMessage({ eventName: 'ready', value: '' }, window.location.origin);

  }, function () {
    document.body.innerHTML = '<center style="margin-top:10%;">Error loading resource files. Please check browser console.</center>';
  });
})();

function parseDiagram(value) {
  if (typeof value !== 'string' || value.length > window.MAX_REQUEST_SIZE ||
      /<!DOCTYPE|<!ENTITY/i.test(value)) {
    return null;
  }
  var doc = new DOMParser().parseFromString(value, 'application/xml');
  var model = doc.documentElement;
  if (model.nodeName !== 'mxGraphModel' || !model.firstElementChild ||
      model.firstElementChild.nodeName !== 'root' || doc.getElementsByTagName('parsererror').length) {
    return null;
  }
  var root = model.firstElementChild;
  if (root.childElementCount < 2 || root.getElementsByTagName('mxCell').length < 2) return null;
  var count = 0;
  function check(node, depth) {
    if (++count > 50000 || depth > 128) return false;
    for (var child = node.firstElementChild; child; child = child.nextElementSibling) {
      if (!check(child, depth + 1)) return false;
    }
    return true;
  }
  return check(model, 0) ? model : null;
}

function addPostMessageListener(graphEditor) {
  var canExport = false;
  window.addEventListener('message', function (event) {
    if (window.parent === window || event.source !== window.parent ||
        event.origin !== window.location.origin || event.origin === 'null' ||
        !event.data || !event.data.eventName) {
      return
    }
    switch (event.data.eventName) {
      case 'setData':
        var value = event.data.value;
        canExport = false;
        var model = value === '' ? null : parseDiagram(value);
        if (value !== '' && !model) {
          window.parent.postMessage({ eventName: 'setData:error' }, window.location.origin);
          return;
        }
        var documentName = 'cherry-drawio-' + new Date().getTime();
        try {
          graphEditor.setGraphXml(null);
          if (model) {
            var cells = graphEditor.graph.importGraphModel(model);
            if (!cells.length && model.firstElementChild.childElementCount > 2) {
              throw new Error('Incomplete diagram');
            }
          }
        } catch (error) {
          window.parent.postMessage({ eventName: 'setData:error' }, window.location.origin);
          return;
        }
        canExport = true;
        graphEditor.setFilename(documentName);
        window.parent.postMessage({ eventName: 'setData:success', value: '' }, window.location.origin);
        break;
      case 'getData':
        if (!canExport) return;
        editorUIInstance.editor.graph.stopEditing();
        var xmlData = mxUtils.getXml(editorUIInstance.editor.getGraphXml());
        if (!parseDiagram(xmlData)) {
          window.parent.postMessage({ eventName: 'getData:error' }, window.location.origin);
          return;
        }
        editorUIInstance.exportImage(2, "#ffffff", true, null, true, 50, null, "png", function (base64, filename) {
          window.parent.postMessage({
            mceAction: 'getData:success',
            eventName: 'getData:success',
            value: {
              xmlData: xmlData,
              base64: base64,
            }
          }, window.location.origin);
        })
        break;
      case 'ready?':
        window.parent.postMessage({ eventName: 'ready', value: '' }, window.location.origin);
        break;
      default:
        break;
    }
  });
}
