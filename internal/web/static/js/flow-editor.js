(function() {
  var IDLE_DELAY = 2000;
  var CEILING = 15000;

  var initEl = document.getElementById('autosave-init');
  var mountEl = document.getElementById('flow-editor');
  var titleInput = document.getElementById('title');
  var statusEl = document.getElementById('autosave-status');
  var csrfInput = document.querySelector('input[name="csrf_token"]');

  if (!initEl || !mountEl || !titleInput || !csrfInput) return;

  var articleId = initEl.getAttribute('data-article-id') || null;
  var rev = parseInt(initEl.getAttribute('data-rev') || '0', 10);
  var lastHash = initEl.getAttribute('data-hash') || '';
  var rawDoc = mountEl.getAttribute('data-document') || '';

  var doc = rawDoc ? JSON.parse(rawDoc) : { schema: 1, title: '', blocks: [] };
  if (!doc.blocks) doc.blocks = [];
  if (doc.blocks.length === 0) {
    doc.title = '';
    doc.blocks.push({ id: crypto.randomUUID(), type: 'rich_text', html: '' });
  }

  // Detect unsupported schema -- the editor becomes read-only
  var schemaUnsupported = doc.schema && doc.schema > 1;
  if (schemaUnsupported) {
    frozen = true;
  }

  var blocks = doc.blocks.map(function(b) { return { id: b.id, type: b.type, data: b }; });

  var saveTimer = null;
  var ceilingTimer = null;
  var isSaving = false;
  var frozen = false;
  var hasChanges = false;

  function formatTime() {
    var d = new Date();
    return (d.getHours() < 10 ? '0' : '') + d.getHours() + ':' + (d.getMinutes() < 10 ? '0' : '') + d.getMinutes();
  }

  function setStatus(type, msg) {
    if (!statusEl) return;
    statusEl.className = 'text-sm mb-3';
    if (type === 'saving') statusEl.className += ' text-blue-600';
    else if (type === 'saved') statusEl.className += ' text-[#166534]';
    else if (type === 'error') statusEl.className += ' text-red-600 font-semibold';
    statusEl.textContent = msg;
    statusEl.classList.remove('hidden');
  }

  function render() {
    var html = '';

    html += '<div class="flow-title">';
    html += '<h1 class="text-2xl font-bold mb-1">' + escapeHtml(doc.title || '') + '</h1>';
    html += '<p class="text-xs font-mono text-gray-500 mb-4">$.title</p>';
    html += '</div>';

    blocks.forEach(function(b) {
      html += renderBlock(b);
    });

    mountEl.innerHTML = html;
    mountEl.className = 'flow-editor max-w-[720px] mx-auto';

    bindBlockEvents();
  }

  function renderBlock(b) {
    var id = b.id;
    var type = b.type;
    var html = '';
    var gutterHtml = '<div class="flow-gutter w-8 flex-shrink-0"></div>';

    switch (type) {
      case 'rich_text':
        var content = b.data.html || '';
        html += '<div class="flow-block flex mb-4" data-block-id="' + id + '" data-block-type="' + type + '">';
        html += gutterHtml;
        html += '<div class="flow-block-body flex-1">';
        html += '<div class="flow-rich-text border border-gray-300 min-h-[100px] p-3 text-sm" contenteditable="true">' + content + '</div>';
        html += '</div></div>';
        break;

      case 'heading':
        var level = b.data.level || 2;
        var text = b.data.text || '';
        var tag = level === 3 ? 'h3' : 'h2';
        html += '<div class="flow-block flex mb-4" data-block-id="' + id + '" data-block-type="' + type + '">';
        html += gutterHtml;
        html += '<div class="flow-block-body flex-1">';
        html += '<' + tag + ' class="flow-heading border border-transparent hover:border-gray-300 focus:border-gray-300 p-1 -m-1 rounded outline-none" contenteditable="true" data-level="' + level + '">' + escapeHtml(text) + '</' + tag + '>';
        html += '</div></div>';
        break;

      case 'quote':
        var quoteText = b.data.text || '';
        var attribution = b.data.attribution || '';
        html += '<div class="flow-block flex mb-4" data-block-id="' + id + '" data-block-type="' + type + '">';
        html += gutterHtml;
        html += '<div class="flow-block-body flex-1 border-l-4 border-gray-400 pl-4">';
        html += '<div class="flow-quote-text text-sm italic" contenteditable="true">' + escapeHtml(quoteText) + '</div>';
        if (attribution !== undefined) {
          html += '<div class="flow-quote-attribution text-xs text-gray-600 mt-1" contenteditable="true">' + escapeHtml(attribution) + '</div>';
        }
        html += '</div></div>';
        break;

      case 'image':
        html += '<div class="flow-block flex mb-4" data-block-id="' + id + '" data-block-type="' + type + '">';
        html += gutterHtml;
        html += '<div class="flow-block-body flex-1">';
        html += '<figure>';
        html += '<img src="' + escapeAttr(b.data.src || '') + '" alt="' + escapeAttr(b.data.alt || '') + '" class="max-w-full h-auto border border-gray-300">';
        if (b.data.caption) {
          html += '<figcaption class="text-xs text-gray-600 mt-1">' + escapeHtml(b.data.caption) + '</figcaption>';
        }
        html += '</figure>';
        html += '</div></div>';
        break;

      default:
        var rawJson = JSON.stringify(b.data, null, 2);
        html += '<div class="flow-block flex mb-4" data-block-id="' + id + '" data-block-type="' + type + '">';
        html += gutterHtml;
        html += '<div class="flow-block-body flex-1 border border-dashed border-gray-400 rounded p-3 bg-gray-50">';
        html += '<p class="text-sm font-semibold text-gray-700 mb-1">Unknown block, type: ' + escapeHtml(type) + ', preserved, not editable</p>';
        html += '<details class="text-xs"><summary class="cursor-pointer text-gray-500 hover:text-gray-700">Raw JSON</summary>';
        html +='<pre class="mt-1 p-2 bg-gray-100 rounded overflow-auto max-h-[200px] text-gray-600">' + escapeHtml(rawJson) + '</pre>';
        html += '</details>';
        html += '</div></div>';
    }

    return html;
  }

  function bindBlockEvents() {
    mountEl.querySelectorAll('[contenteditable="true"]').forEach(function(el) {
      el.addEventListener('input', scheduleSave);
    });
  }

  function escapeHtml(s) {
    if (!s) return '';
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function escapeAttr(s) {
    if (!s) return '';
    return s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  }

  function buildDocument() {
    var newBlocks = [];
    mountEl.querySelectorAll('.flow-block').forEach(function(blockEl) {
      var id = blockEl.getAttribute('data-block-id');
      var type = blockEl.getAttribute('data-block-type');
      var data = { id: id, type: type };

      switch (type) {
        case 'rich_text':
          var rtEl = blockEl.querySelector('.flow-rich-text');
          data.html = rtEl ? rtEl.innerHTML : '';
          break;
        case 'heading':
          var hEl = blockEl.querySelector('.flow-heading');
          data.text = hEl ? hEl.textContent : '';
          data.level = parseInt(hEl ? hEl.getAttribute('data-level') : '2', 10);
          break;
        case 'quote':
          var qtEl = blockEl.querySelector('.flow-quote-text');
          var atEl = blockEl.querySelector('.flow-quote-attribution');
          data.text = qtEl ? qtEl.textContent : '';
          data.attribution = atEl ? atEl.textContent : '';
          break;
        case 'image':
          var origBlock = blocks.find(function(b) { return b.id === id; });
          if (origBlock) {
            data.src = origBlock.data.src || '';
            data.alt = origBlock.data.alt || '';
            data.caption = origBlock.data.caption || '';
            data.decorative = origBlock.data.decorative || false;
          }
          break;
        default:
          var orig = blocks.find(function(b) { return b.id === id; });
          if (orig) data = orig.data;
      }

      newBlocks.push(data);
    });

    return {
      schema: 1,
      title: titleInput.value,
      blocks: newBlocks
    };
  }

  function buildDocStr() {
    return JSON.stringify(buildDocument());
  }

  async function sha256(str) {
    var enc = new TextEncoder();
    var hash = await crypto.subtle.digest('SHA-256', enc.encode(str));
    return Array.from(new Uint8Array(hash)).map(function(b) { return (b < 16 ? '0' : '') + b.toString(16); }).join('');
  }

  function getCSRFToken() {
    if (csrfInput) return csrfInput.value;
    try {
      var m = document.cookie.match(/(?:^|;\s*)csrf_token=([^;]*)/);
      return m ? m[1] : '';
    } catch(e) { return ''; }
  }

  async function doSave() {
    if (isSaving || frozen) return;

    setStatus('saving', 'Saving\u2026');
    isSaving = true;

    var docStr = buildDocStr();
    var docObj = buildDocument();
    var bodyObj = { document: docObj, rev: rev };
    var csrf = getCSRFToken();

    try {
      var url = articleId ? '/admin/articles/' + articleId + '/autosave' : '/admin/articles/autosave';
      var resp = await fetch(url, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-CSRF-Token': csrf
        },
        body: JSON.stringify(bodyObj)
      });

      if (resp.ok) {
        var data = await resp.json();
        if (data.id) {
          articleId = data.id;
          initEl.setAttribute('data-article-id', articleId);
          window.history.replaceState({}, '', '/admin/articles/' + articleId + '/edit');
          var forms = document.querySelectorAll('form');
          for (var i = 0; i < forms.length; i++) {
            var action = forms[i].getAttribute('action') || '';
            if (action === '/admin/articles') {
              forms[i].setAttribute('action', '/admin/articles/' + articleId);
            }
          }
        }
        rev = data.rev;
        lastHash = data.hash;
        hasChanges = false;
        setStatus('saved', 'Saved ' + formatTime());
        clearTimeout(ceilingTimer);
        ceilingTimer = null;
      } else if (resp.status === 409) {
        var conflict = await resp.json();
        var clientHash = await sha256(docStr);
        if (conflict.hash === clientHash) {
          rev = conflict.rev;
          lastHash = conflict.hash;
          hasChanges = false;
          setStatus('saved', 'Saved ' + formatTime());
        } else {
          frozen = true;
          setStatus('error', 'Save conflict. Someone else saved a different version. Reload to see their changes (yours will be lost).');
          clearTimeout(saveTimer);
          clearTimeout(ceilingTimer);
          ceilingTimer = null;
        }
      } else if (resp.status === 403) {
        setStatus('error', 'Session expired. Please reload the page.');
        frozen = true;
      } else {
        setStatus('error', 'Save failed. Check your connection and try again.');
      }
    } catch(e) {
      setStatus('error', 'Save failed. Check your connection and try again.');
    }
    isSaving = false;
  }

  function scheduleSave() {
    if (frozen) return;
    hasChanges = true;
    clearTimeout(saveTimer);
    saveTimer = setTimeout(function() {
      doSave();
    }, IDLE_DELAY);
    if (!ceilingTimer) {
      ceilingTimer = setTimeout(function() {
        if (!isSaving) doSave();
      }, CEILING);
    }
  }

  titleInput.addEventListener('input', scheduleSave);

  window.addEventListener('pagehide', function() {
    if (!hasChanges || frozen) return;
    var docObj = buildDocument();
    var bodyObj = { document: docObj, rev: rev };
    var csrf = getCSRFToken();
    var url = articleId ? '/admin/articles/' + articleId + '/autosave' : '/admin/articles/autosave';
    fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
      body: JSON.stringify(bodyObj),
      keepalive: true
    });
  });

  document.querySelectorAll('form').forEach(function(form) {
    form.addEventListener('submit', function() {
      var docObj = buildDocument();
      document.querySelectorAll('[name="body"]').forEach(function(el) {
        el.value = JSON.stringify(docObj);
      });
      document.querySelectorAll('[name="title"]').forEach(function(el) {
        if (el !== titleInput) {
          el.value = titleInput.value;
        }
      });
    });
  });

  render();
})();