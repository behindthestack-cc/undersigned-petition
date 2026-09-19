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

  var blocks = doc.blocks.map(function(b) { return { id: b.id, type: b.type, data: b }; });

  var saveTimer = null;
  var ceilingTimer = null;
  var isSaving = false;
  var frozen = false;
  var hasChanges = false;

  var recoveryData = null;
  var menuBlockId = null;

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

  function injectStyles() {
    var style = document.createElement('style');
    style.textContent = [
      '.flow-block .flow-handle { opacity: 0; transition: opacity 0.15s; cursor: pointer; user-select: none; color: #9ca3af; font-size: 1.125rem; line-height: 1; width: 100%; text-align: center; background: none; border: none; padding: 0; }',
      '.flow-block:hover .flow-handle, .flow-block:focus-within .flow-handle { opacity: 1; }',
      '.flow-handle:hover { color: #374151; }',
      '.flow-menu { display: none; position: absolute; left: 0; top: 100%; margin-top: 2px; background: #fff; border: 1px solid #d1d5db; border-radius: 4px; box-shadow: 0 4px 12px rgba(0,0,0,0.15); z-index: 50; min-width: 130px; }',
      '.flow-menu.open { display: block; }',
      '.flow-menu-btn { display: block; width: 100%; text-align: left; padding: 6px 12px; font-size: 0.875rem; background: none; border: none; cursor: pointer; }',
      '.flow-menu-btn:hover { background: #f3f4f6; }',
      '.flow-menu-btn.danger { color: #dc2626; }',
      '.flow-menu-btn.danger:hover { background: #fef2f2; }',
      '.flow-recovery-strip { display: flex; align-items: center; gap: 8px; padding: 8px 12px; background: #fffbeb; border: 1px solid #fcd34d; border-radius: 4px; font-size: 0.875rem; margin-bottom: 1rem; }',
      '.flow-recovery-strip .flow-undo-btn { font-weight: 600; color: #2563eb; background: none; border: none; cursor: pointer; padding: 2px 6px; }',
      '.flow-recovery-strip .flow-undo-btn:hover { text-decoration: underline; }',
      '.flow-recovery-strip .flow-dismiss-btn { margin-left: auto; color: #6b7280; background: none; border: none; cursor: pointer; font-size: 1.125rem; line-height: 1; padding: 0 4px; }',
      '.flow-recovery-strip .flow-dismiss-btn:hover { color: #111827; }'
    ].join(' ');
    document.head.appendChild(style);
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

    if (recoveryData) {
      html += renderRecoveryStrip();
    }

    mountEl.innerHTML = html;
    mountEl.className = 'flow-editor max-w-[720px] mx-auto';

    bindBlockEvents();
  }

  function getBlockTypeTopOffset(type, level) {
    switch (type) {
      case 'rich_text': return '0';
      case 'heading': return level === 3 ? '4px' : '8px';
      case 'quote': return '2px';
      case 'image': return '0';
      default: return '0';
    }
  }

  function renderBlock(b) {
    var id = b.id;
    var type = b.type;
    var html = '';
    var topOffset = getBlockTypeTopOffset(type, b.data.level);
    var gutterHtml = '<div class="flow-gutter w-8 flex-shrink-0 relative" style="padding-top:' + topOffset + '">'
      + '<button class="flow-handle" data-block-id="' + id + '" title="Block menu">&#x283F;</button>'
      + '<div class="flow-menu" data-block-id="' + id + '">'
      + '<button class="flow-menu-btn" data-action="duplicate" data-block-id="' + id + '">Duplicate</button>'
      + '<button class="flow-menu-btn danger" data-action="delete" data-block-id="' + id + '">Delete</button>'
      + '</div></div>';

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
        html += '<div class="flow-block flex mb-4 text-gray-400 text-xs italic" data-block-id="' + id + '">';
        html += gutterHtml;
        html += '<div class="flow-block-body flex-1 p-2">Unknown block type: ' + type + '</div>';
        html += '</div>';
    }

    return html;
  }

  function renderRecoveryStrip() {
    if (!recoveryData) return '';
    var msg = recoveryData.message || 'Block removed';
    return '<div class="flow-recovery-strip" data-recovery="1">'
      + '<span>' + escapeHtml(msg) + '</span>'
      + '<button class="flow-undo-btn">Undo</button>'
      + '<button class="flow-dismiss-btn">&times;</button>'
      + '</div>';
  }

  function bindBlockEvents() {
    mountEl.querySelectorAll('[contenteditable="true"]').forEach(function(el) {
      el.addEventListener('input', onContentInput);
      el.addEventListener('keydown', onContentKeydown);
    });

    mountEl.addEventListener('click', function(e) {
      var handle = e.target.closest('.flow-handle');
      if (handle) {
        e.stopPropagation();
        toggleMenu(handle.getAttribute('data-block-id'));
        return;
      }

      var menuBtn = e.target.closest('.flow-menu-btn');
      if (menuBtn) {
        e.stopPropagation();
        var action = menuBtn.getAttribute('data-action');
        var blockId = menuBtn.getAttribute('data-block-id');
        if (action === 'duplicate') {
          duplicateBlock(blockId);
        } else if (action === 'delete') {
          deleteBlock(blockId);
        }
        closeMenu();
        return;
      }

      var undoBtn = e.target.closest('.flow-undo-btn');
      if (undoBtn) {
        e.stopPropagation();
        undoDelete();
        return;
      }

      var dismissBtn = e.target.closest('.flow-dismiss-btn');
      if (dismissBtn) {
        e.stopPropagation();
        dismissRecoveryStrip();
        return;
      }

      closeMenu();
    });

    document.addEventListener('click', function() {
      closeMenu();
    });
  }

  function onContentInput(e) {
    dismissRecoveryStrip();
    scheduleSave();
  }

  function onContentKeydown(e) {
    if (e.key === 'Backspace') {
      var el = e.target;
      if (!el.isContentEditable) return;
      var text = el.textContent.trim();
      var inner = el.innerHTML.trim();
      if (text !== '' && inner !== '' && inner !== '<br>') return;

      e.preventDefault();
      var blockEl = el.closest('.flow-block');
      if (!blockEl) return;
      var blockId = blockEl.getAttribute('data-block-id');
      handleEmptyBackspace(blockId, blockEl);
    }
  }

  function handleEmptyBackspace(blockId, blockEl) {
    var blockIdx = -1;
    for (var i = 0; i < blocks.length; i++) {
      if (blocks[i].id === blockId) { blockIdx = i; break; }
    }
    if (blockIdx < 0) return;

    var prevBlockEl = blockEl.previousElementSibling;
    while (prevBlockEl && !prevBlockEl.classList.contains('flow-block')) {
      prevBlockEl = prevBlockEl.previousElementSibling;
    }

    var typeLabel = blockTypeLabel(blocks[blockIdx]);
    showRecoveryStrip(blocks[blockIdx], 'Deleted ' + typeLabel);

    blocks.splice(blockIdx, 1);
    hasChanges = true;

    render();

    if (prevBlockEl) {
      var prevId = prevBlockEl.getAttribute('data-block-id');
      focusBlockContent(prevId);
    }
  }

  function toggleMenu(blockId) {
    if (menuBlockId === blockId) {
      closeMenu();
      return;
    }
    closeMenu();
    menuBlockId = blockId;
    var menuEl = mountEl.querySelector('.flow-menu[data-block-id="' + blockId + '"]');
    if (menuEl) menuEl.classList.add('open');
  }

  function closeMenu() {
    if (menuBlockId) {
      var prev = mountEl.querySelector('.flow-menu[data-block-id="' + menuBlockId + '"]');
      if (prev) prev.classList.remove('open');
      menuBlockId = null;
    }
  }

  function duplicateBlock(blockId) {
    var blockIdx = -1;
    for (var i = 0; i < blocks.length; i++) {
      if (blocks[i].id === blockId) { blockIdx = i; break; }
    }
    if (blockIdx < 0) return;

    var orig = blocks[blockIdx];
    var copy = {
      id: crypto.randomUUID(),
      type: orig.type,
      data: JSON.parse(JSON.stringify(orig.data))
    };
    copy.data.id = copy.id;

    blocks.splice(blockIdx + 1, 0, copy);
    hasChanges = true;

    var typeLabel = blockTypeLabel(orig);
    showRecoveryStrip(copy, 'Duplicated ' + typeLabel);

    render();

    scheduleSave();
  }

  function deleteBlock(blockId) {
    var blockIdx = -1;
    for (var i = 0; i < blocks.length; i++) {
      if (blocks[i].id === blockId) { blockIdx = i; break; }
    }
    if (blockIdx < 0) return;

    var typeLabel = blockTypeLabel(blocks[blockIdx]);
    showRecoveryStrip(blocks[blockIdx], 'Deleted ' + typeLabel);

    blocks.splice(blockIdx, 1);
    hasChanges = true;

    render();

    scheduleSave();
  }

  function blockTypeLabel(b) {
    switch (b.type) {
      case 'rich_text': return 'text';
      case 'heading': return 'heading';
      case 'quote': return 'quote';
      case 'image': return 'image';
      default: return 'block';
    }
  }

  function showRecoveryStrip(blockData, message) {
    recoveryData = {
      blockData: JSON.parse(JSON.stringify(blockData)),
      message: message
    };
  }

  function dismissRecoveryStrip() {
    if (!recoveryData) return;
    recoveryData = null;
    var strip = mountEl.querySelector('.flow-recovery-strip');
    if (strip) strip.remove();
  }

  function undoDelete() {
    if (!recoveryData) return;
    var restored = recoveryData.blockData;

    blocks.push({
      id: restored.id,
      type: restored.type,
      data: JSON.parse(JSON.stringify(restored.data))
    });

    recoveryData = null;
    hasChanges = true;

    render();

    focusBlockContent(restored.id);

    scheduleSave();
  }

  function focusBlockContent(blockId) {
    var blockEl = mountEl.querySelector('.flow-block[data-block-id="' + blockId + '"]');
    if (!blockEl) return;
    var editable = blockEl.querySelector('[contenteditable="true"]');
    if (editable) {
      editable.focus();
      try {
        var sel = window.getSelection();
        var range = document.createRange();
        range.selectNodeContents(editable);
        range.collapse(false);
        sel.removeAllRanges();
        sel.addRange(range);
      } catch(e) {}
    }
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

  injectStyles();
  render();
})();