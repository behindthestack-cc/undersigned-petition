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
  var autosaveUrl = initEl.getAttribute('data-autosave-url') || (articleId ? '/admin/articles/' + articleId + '/autosave' : '/admin/articles/autosave');
  var rev = parseInt(initEl.getAttribute('data-rev') || '0', 10);
  var lastHash = initEl.getAttribute('data-hash') || '';
  var rawDoc = mountEl.getAttribute('data-document') || '';

  var frozen = false;
  var hasChanges = false;
  var saveTimer = null;
  var ceilingTimer = null;
  var isSaving = false;

  var doc = rawDoc ? JSON.parse(rawDoc) : { schema: 1, title: '', blocks: [] };
  if (!doc.blocks) doc.blocks = [];
  if (doc.blocks.length === 0) {
    doc.title = '';
    doc.blocks.push({ id: crypto.randomUUID(), type: 'rich_text', html: '' });
  }

  if (doc.schema && doc.schema > 1) {
    frozen = true;
  }

  var blocks = doc.blocks.map(function(b) { return { id: b.id, type: b.type, data: b }; });

// Picker state
  var pickerActive = false;
  var pickerGapIndex = -1;
  var pickerReplaceBlockId = null;
  var pickerFilter = '';
  var toolbarEl = null;
  var savedRange = null;
  var recoveryData = null;
  var menuBlockId = null;
  var dragBlockId = null;
  var touchState = null;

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

var pickerTypes = [
    { type: 'rich_text', label: 'Text', defaultData: function() { return { html: '' }; } },
    { type: 'heading', label: 'Heading', defaultData: function() { return { text: '', level: 2 }; } },
    { type: 'image', label: 'Image', defaultData: function() { return { src: '', alt: '', title: '', caption: '', decorative: false }; } },
    { type: 'quote', label: 'Quote', defaultData: function() { return { text: '', attribution: '' }; } }
  ];

  function escapeHtml(s) {
    if (!s) return '';
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/\"/g, '&quot;');
  }

  function escapeAttr(s) {
    if (!s) return '';
    return s.replace(/&/g, '&amp;').replace(/\"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  }

  function headingTag(level) {
    return level === 3 ? 'h3' : 'h2';
  }

  function headingLabel(level) {
    return level === 3 ? 'H3' : 'H2';
  }

  function findBlockIndex(blockId) {
    for (var i = 0; i < blocks.length; i++) {
      if (blocks[i].id === blockId) return i;
    }
    return -1;
  }

  function injectStyles() {
    var style = document.createElement('style');
    style.textContent = [
      '.flow-handle { opacity: 0; transition: opacity 0.15s; cursor: grab; user-select: none; color: #9ca3af; font-size: 1.125rem; line-height: 1; width: 100%; text-align: center; background: none; border: none; padding: 0; }',
      '.flow-block:hover .flow-handle, .flow-block:focus-within .flow-handle { opacity: 1; }',
      '.flow-handle:active { cursor: grabbing; }',
      '.flow-handle:hover { color: #374151; }',
      '.flow-gap.drop-active .flow-gap-rule { background: #7c3aed; height: 4px; }',
      '.flow-block.drag-source { opacity: 0.4; }',
      '.flow-block.dragging { transform: scale(1.02); box-shadow: 0 8px 24px rgba(0,0,0,0.15); z-index: 100; position: relative; background: white; }',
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

    // Render gaps and blocks
    for (var i = 0; i <= blocks.length; i++) {
      html += renderGap(i);
      if (i < blocks.length) {
        html += renderBlock(blocks[i]);
      }
    }

    if (recoveryData) {
      html += renderRecoveryStrip();
    }

    mountEl.innerHTML = html;
    mountEl.className = 'flow-editor max-w-[720px] mx-auto relative';

    bindBlockEvents();
    bindGapEvents();
    bindPickerDismiss();
    initToolbar();

    if (pickerActive) {
      renderPicker();
    }
  }

  function renderGap(index) {
    var isLast = index >= blocks.length;
    var label = isLast ? '' : 'Insert block';
    var extraClass = isLast ? ' flow-gap-last' : '';
    return '<div class="flow-gap' + extraClass + '" data-gap-index="' + index + '" title="' + label + '">' +
      '<div class="flow-gap-rule"></div>' +
      '<button class="flow-gap-plus" data-gap-index="' + index + '">\u2795</button>' +
      '</div>';
  }

  function getCaretOffset(el) {
    var sel = window.getSelection();
    if (!sel || !sel.rangeCount) return -1;
    var range = sel.getRangeAt(0);
    var pre = range.cloneRange();
    pre.selectNodeContents(el);
    pre.setEnd(range.endContainer, range.endOffset);
    return pre.toString().length;
  }

  function isPlainSlot(blockEl) {
    if (!blockEl) return false;
    var type = blockEl.getAttribute('data-block-type');
    return type === 'heading' || type === 'quote';
  }

  function isQuoteAttribution(el) {
    return el.classList.contains('flow-quote-attribution');
  }

  function insertPlainText(plainText) {
    if (!plainText) return;
    document.execCommand('insertText', false, plainText);
    scheduleSave();
  }

  function uploadClipboardFile(file, gapIndex) {
    setStatus('saving', 'Uploading image\u2026');
    var formData = new FormData();
    formData.append('csrf_token', getCSRFToken());
    formData.append('file', file);
    fetch('/admin/uploads', {
      method: 'POST',
      body: formData
    }).then(function(resp) {
      if (!resp.ok) return resp.text().then(function(text) { throw new Error(text); });
      return resp.json();
    }).then(function(data) {
      var defaultData = { src: data.path, alt: '', title: '', caption: '', decorative: false };
      var newBlock = { id: crypto.randomUUID(), type: 'image' };
      for (var key in defaultData) newBlock[key] = defaultData[key];
      var idx = gapIndex >= 0 ? gapIndex : blocks.length;
      blocks.splice(idx, 0, { id: newBlock.id, type: 'image', data: newBlock });
      hasChanges = true;
      render();
      scheduleSave();
      setStatus('saved', 'Image pasted');
    }).catch(function(err) {
      setStatus('error', 'Upload failed: ' + err.message);
    });
  }

  function onPaste(e) {
    var target = e.target;
    if (!target.isContentEditable && target !== titleInput) return;

    var html = e.clipboardData.getData('text/html');
    var plainText = e.clipboardData.getData('text/plain');
    var items = Array.from(e.clipboardData.items || []);

    // Clipboard image file (screenshot), only when no HTML
    if (!html) {
      for (var ci = 0; ci < items.length; ci++) {
        if (items[ci].type.startsWith('image/')) {
          var file = items[ci].getAsFile();
          if (file) {
            e.preventDefault();
            var blockEl = target.closest('.flow-block');
            var idx = blockEl ? parseInt(blockEl.getAttribute('data-gap-index') || '-1', 10) : -1;
            if (idx < 0) {
              for (var gi = 0; gi <= blocks.length; gi++) {
                var gapEl = mountEl.querySelector('.flow-gap[data-gap-index="' + gi + '"]');
                if (gapEl) { idx = gi; break; }
              }
            }
            uploadClipboardFile(file, idx >= 0 ? idx : blocks.length);
            return;
          }
        }
      }
    }

    if (target === titleInput) {
      e.preventDefault();
      var text = plainText || html || '';
      text = PasteSplitter.flattenToPlainText(text);
      document.execCommand('insertText', false, text);
      scheduleSave();
      return;
    }

    var blockEl = target.closest('.flow-block');
    if (!blockEl) return;

    if (isPlainSlot(blockEl) || isQuoteAttribution(target)) {
      e.preventDefault();
      var text = plainText || html || '';
      text = PasteSplitter.flattenToPlainText(text);
      document.execCommand('insertText', false, text);
      scheduleSave();
      return;
    }

    var type = blockEl.getAttribute('data-block-type');
    if (type !== 'rich_text') return;

    e.preventDefault();

    if (!html) {
      insertPlainText(plainText);
      return;
    }

    var result = PasteSplitter.parsePastedHTML(html);
    if (result.blocks.length === 0 && result.imagesSkipped === 0) {
      insertPlainText(plainText);
      return;
    }

    var blockId = blockEl.getAttribute('data-block-id');
    var blockIdx = findBlockIndex(blockId);
    if (blockIdx < 0) {
      insertPlainText(plainText);
      return;
    }

    var caretOffset = getCaretOffset(target);
    var splitResult = PasteSplitter.splitAtCaret(blocks, blockIdx, caretOffset, result.blocks);

    if (splitResult.insertedAt < 0) {
      insertPlainText(plainText);
      return;
    }

    blocks = splitResult.blocks;
    hasChanges = true;

    var msg = 'Pasted ' + result.blocks.length + ' block' + (result.blocks.length > 1 ? 's' : '');
    if (result.imagesSkipped > 0) {
      msg += ' \u00b7 ' + result.imagesSkipped + ' image' + (result.imagesSkipped > 1 ? 's' : '') + ' skipped';
    }

    dismissRecoveryStrip();
    showRecoveryStrip(blocks[splitResult.insertedAt >= blocks.length ? blockIdx : splitResult.insertedAt], msg);
    render();
    scheduleSave();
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
      + '<button class="flow-handle" draggable="true" data-block-id="' + id + '" title="Block menu">&#x283F;</button>'
      + '<div class="flow-menu" data-block-id="' + id + '">'
      + renderMenuItems(id, type)
      + '</div></div>';

    switch (type) {
      case 'rich_text':
        var content = b.data.html || '';
        html += '<div class="flow-block flex mb-4" data-block-id="' + id + '" data-block-type="' + type + '">';
        html += gutterHtml;
        html += '<div class="flow-block-body flex-1">';
        html += '<div class="flow-rich-text border border-gray-300 min-h-[100px] p-3 text-sm" contenteditable="true">' + content + '</div>';
        html += '</div>';
        break;

      case 'heading':
        var level = b.data.level || 2;
        var text = b.data.text || '';
        var tag = headingTag(level);
        var levelLabel = headingLabel(level);
        html += '<div class="flow-block flex mb-4" data-block-id="' + id + '" data-block-type="' + type + '">';
        html += '<div class="flow-gutter w-8 flex-shrink-0 relative" style="padding-top:' + topOffset + '">'
          + '<button type="button" class="flow-heading-level text-xs font-mono text-gray-400 hover:text-gray-700 focus:text-gray-700 cursor-pointer bg-transparent border border-gray-200 hover:border-gray-400 rounded px-1 py-0.5 leading-tight" title="Toggle heading level">' + levelLabel + '</button>'
          + '<button class="flow-handle" draggable="true" data-block-id="' + id + '" title="Block menu">&#x283F;</button>'
          + '<div class="flow-menu" data-block-id="' + id + '">'
          + renderMenuItems(id, type)
          + '</div></div>';
        html += '<div class="flow-block-body flex-1">';
        html += '<' + tag + ' class="flow-heading border border-transparent hover:border-gray-300 focus:border-gray-300 p-1 -m-1 rounded outline-none" contenteditable="true" data-level="' + level + '">' + escapeHtml(text) + '</' + tag + '>';
        html += '</div>';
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
        html += '</div>';
        break;

      case 'image':
        var src = b.data.src || '';
        var alt = b.data.alt || '';
        var decorative = b.data.decorative || false;
        var caption = b.data.caption || '';
        html += '<div class="flow-block flex mb-4" data-block-id="' + id + '" data-block-type="' + type + '">';
        html += gutterHtml;
        html += '<div class="flow-block-body flex-1">';
        if (src) {
          html += '<figure>';
          html += '<img src="' + escapeAttr(src) + '" alt="' + escapeAttr(alt) + '" class="max-w-full h-auto border border-gray-300 mb-2">';
          if (caption) {
            html += '<figcaption class="text-xs text-gray-600 mt-1 mb-2">' + escapeHtml(caption) + '</figcaption>';
          }
          html += '</figure>';
        } else {
          html += '<p class="text-sm text-gray-500 italic mb-2">No image uploaded</p>';
        }
html += '<div class="flex items-center gap-2 mb-1">';
        html += '<label class="text-xs font-medium text-gray-700">Alt text:</label>';
        html += '<input type="text" class="flow-img-alt flex-1 border border-gray-300 px-2 py-1 text-xs" value="' + escapeAttr(alt) + '" data-block-id="' + id + '" placeholder="Describe the image">';
        html += '</div>';
        html += '<div class="flex items-center gap-2">';
        html += '<label class="text-xs font-medium text-gray-700 flex items-center gap-1">';
        html += '<input type="checkbox" class="flow-img-decorative" data-block-id="' + id + '"' + (decorative ? ' checked' : '') + '>';
        html += ' Decorative';
        html += '</label>';
        html += '<button class="flow-img-replace text-xs text-blue-600 underline cursor-pointer bg-transparent border-none" data-block-id="' + id + '">Replace</button>';
        html += '</div>';
        html += '<input type="hidden" class="flow-img-src" data-block-id="' + id + '" value="' + escapeAttr(src) + '">';
        html += '<input type="hidden" class="flow-img-caption" data-block-id="' + id + '" value="' + escapeAttr(caption) + '">';
        html += '</div>';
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
        html += '</div>';
    }

    html += '<button class="flow-block-mobile-menu" data-block-id="' + id + '" title="Block menu">&#x22EE;</button>';
    html += '</div>';

    return html;
  }

  function renderMenuItems(blockId, blockType) {
    var items = '';
    items += '<button class="flow-menu-btn" data-action="duplicate" data-block-id="' + blockId + '">Duplicate</button>';
    if (blockUtils.canConvert(blockType)) {
      var targetTypes = [];
      if (blockType === 'rich_text') { targetTypes = ['heading', 'quote']; }
      else if (blockType === 'heading') { targetTypes = ['rich_text', 'quote']; }
      else if (blockType === 'quote') { targetTypes = ['rich_text', 'heading']; }
      targetTypes.forEach(function(t) {
        var label = blockDisplayLabel(t);
        items += '<button class="flow-menu-btn" data-action="convert" data-block-id="' + blockId + '" data-target-type="' + t + '">Turn into ' + label + '</button>';
      });
    }
    items += '<button class="flow-menu-btn danger" data-action="delete" data-block-id="' + blockId + '">Delete</button>';
    return items;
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

    mountEl.querySelectorAll('.flow-img-alt').forEach(function(el) {
      el.addEventListener('input', function() {
        dismissRecoveryStrip();
        scheduleSave();
      });
    });

    mountEl.querySelectorAll('.flow-img-decorative').forEach(function(el) {
      el.addEventListener('change', function() {
        dismissRecoveryStrip();
        scheduleSave();
      });
    });

    mountEl.querySelectorAll('.flow-heading-level').forEach(function(btn) {
      btn.addEventListener('click', function(e) {
        var blockEl = e.currentTarget.closest('.flow-block');
        if (!blockEl) return;
        var headingEl = blockEl.querySelector('.flow-heading');
        if (!headingEl) return;
        var currentLevel = parseInt(headingEl.getAttribute('data-level') || '2', 10);
        var newLevel = currentLevel === 2 ? 3 : 2;
        var newTag = headingTag(newLevel);
        var text = headingEl.textContent || '';
        var newEl = document.createElement(newTag);
        newEl.className = headingEl.className;
        newEl.setAttribute('contenteditable', 'true');
        newEl.setAttribute('data-level', '' + newLevel);
        newEl.textContent = text;
        headingEl.parentNode.replaceChild(newEl, headingEl);
        btn.textContent = headingLabel(newLevel);
        newEl.addEventListener('input', scheduleSave);
        newEl.focus();
        scheduleSave();
      });
    });

    mountEl.addEventListener('click', function(e) {
      var menuToggle = e.target.closest('.flow-handle, .flow-block-mobile-menu');
      if (menuToggle) {
        e.stopPropagation();
        toggleMenu(menuToggle.getAttribute('data-block-id'));
        return;
      }

      var replaceBtn = e.target.closest('.flow-img-replace');
      if (replaceBtn) {
        e.stopPropagation();
        var blockId = replaceBtn.getAttribute('data-block-id');
        replaceBlockImage(blockId);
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
        } else if (action === 'convert') {
          var targetType = menuBtn.getAttribute('data-target-type');
          convertBlock(blockId, targetType);
        }
        closeMenu();
        return;
      }

      var undoBtn = e.target.closest('.flow-undo-btn');
      if (undoBtn) {
        e.stopPropagation();
        restoreBlock();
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

    mountEl.querySelectorAll('.flow-handle').forEach(function(handle) {
      handle.addEventListener('dragstart', onHandleDragStart);
    });

    mountEl.querySelectorAll('.flow-gap').forEach(function(gap) {
      gap.addEventListener('dragover', onGapDragOver);
      gap.addEventListener('dragleave', onGapDragLeave);
      gap.addEventListener('drop', onGapDrop);
    });

    document.addEventListener('dragend', clearDragStyles);

    mountEl.querySelectorAll('.flow-block').forEach(function(block) {
      block.addEventListener('touchstart', onBlockTouchStart, { passive: true });
      block.addEventListener('touchmove', onBlockTouchMove, { passive: false });
      block.addEventListener('touchend', onBlockTouchEnd);
    });

    mountEl.addEventListener('paste', onPaste);
  }

  function onContentInput(e) {
    dismissRecoveryStrip();
    scheduleSave();
  }

  function onContentKeydown(e) {
    if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
      e.preventDefault();
      var blockEl = e.target.closest('.flow-block');
      if (!blockEl) return;
      var blockId = blockEl.getAttribute('data-block-id');
      var currentIdx = findBlockIndex(blockId);
      if (currentIdx < 0) return;
      var isUp = e.key === 'ArrowUp';
      if (isUp ? currentIdx === 0 : currentIdx === blocks.length - 1) return;
      reorderBlock(blockId, isUp ? currentIdx : currentIdx + 2);
      return;
    }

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
    var blockIdx = findBlockIndex(blockId);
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
    var blockIdx = findBlockIndex(blockId);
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
    var blockIdx = findBlockIndex(blockId);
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

  function blockDisplayLabel(type) {
    for (var i = 0; i < pickerTypes.length; i++) {
      if (pickerTypes[i].type === type) return pickerTypes[i].label;
    }
    return '';
  }

  function showRecoveryStrip(blockData, message, index) {
    recoveryData = {
      blockData: JSON.parse(JSON.stringify(blockData)),
      message: message
    };
    if (index !== undefined) {
      recoveryData.index = index;
    }
  }

  function dismissRecoveryStrip() {
    if (!recoveryData) return;
    recoveryData = null;
    var strip = mountEl.querySelector('.flow-recovery-strip');
    if (strip) strip.remove();
  }

  function restoreBlock() {
    if (!recoveryData) return;
    var restored = recoveryData.blockData;

    if (recoveryData.index !== undefined && recoveryData.index >= 0 && recoveryData.index <= blocks.length) {
      blocks[recoveryData.index] = {
        id: restored.id,
        type: restored.type,
        data: JSON.parse(JSON.stringify(restored.data))
      };
    } else {
      blocks.push({
        id: restored.id,
        type: restored.type,
        data: JSON.parse(JSON.stringify(restored.data))
      });
    }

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

function bindGapEvents() {
    mountEl.querySelectorAll('.flow-gap-plus').forEach(function(btn) {
      btn.addEventListener('click', function(e) {
        e.stopPropagation();
        var idx = parseInt(btn.getAttribute('data-gap-index'), 10);
        openPicker(idx, null);
      });
    });

    mountEl.querySelectorAll('.flow-gap').forEach(function(gap) {
      gap.addEventListener('click', function(e) {
        if (e.target.classList.contains('flow-gap-plus')) return;
        var idx = parseInt(gap.getAttribute('data-gap-index'), 10);
        openPicker(idx, null);
      });
    });
  }

  function bindPickerDismiss() {
    if (bindPickerDismiss._clickHandler) {
      document.removeEventListener('click', bindPickerDismiss._clickHandler);
    }
    if (bindPickerDismiss._keydownHandler) {
      document.removeEventListener('keydown', bindPickerDismiss._keydownHandler);
    }

    bindPickerDismiss._clickHandler = function(e) {
      if (!pickerActive) return;
      var pickerEl = mountEl.querySelector('.flow-picker');
      if (pickerEl && !pickerEl.contains(e.target) && !e.target.closest('.flow-gap-plus') && !e.target.closest('.flow-gap')) {
        closePicker();
      }
    };

    bindPickerDismiss._keydownHandler = function(e) {
      if (!pickerActive) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        closePicker();
      }
    };

    document.addEventListener('click', bindPickerDismiss._clickHandler);
    document.addEventListener('keydown', bindPickerDismiss._keydownHandler);
  }

  function handleBlockKeydown(e) {
    var el = e.target;
    var blockEl = el.closest('.flow-block');
    if (!blockEl) return;
    var type = blockEl.getAttribute('data-block-type');
    var id = blockEl.getAttribute('data-block-id');

    if (type === 'rich_text' && e.key === '/' && !e.ctrlKey && !e.metaKey) {
      var text = el.textContent || '';
      var inner = el.innerHTML || '';
      var isEmpty = text.trim() === '' && (inner === '' || inner === '<br>');
      if (isEmpty) {
        e.preventDefault();
        openPicker(-1, id);
      }
    }
  }

  function openPicker(gapIndex, replaceBlockId) {
    closePicker();

    pickerActive = true;
    pickerGapIndex = gapIndex;
    pickerReplaceBlockId = replaceBlockId;
    pickerFilter = replaceBlockId ? '' : '';

    renderPicker();
  }

  function renderPicker() {
    var existing = mountEl.querySelector('.flow-picker');
    if (existing) existing.remove();

    var filtered = pickerTypes;
    if (pickerReplaceBlockId) {
      filtered = pickerTypes.filter(function(pt) { return pt.type !== 'image'; });
    }
    if (pickerFilter) {
      var f = pickerFilter.toLowerCase();
      filtered = pickerTypes.filter(function(pt) { return pt.label.toLowerCase().indexOf(f) === 0; });
    }

    var html = '<div class="flow-picker" role="listbox">';
    html += '<div class="flow-picker-arrow"></div>';
    html += '<div class="flow-picker-menu">';
    filtered.forEach(function(pt) {
      html += '<button class="flow-picker-item" data-block-type="' + pt.type + '" role="option">' + escapeHtml(pt.label) + '</button>';
    });
    html += '</div>';
    html += '</div>';

    mountEl.insertAdjacentHTML('beforeend', html);

    var pickerEl = mountEl.querySelector('.flow-picker');
    pickerEl.querySelectorAll('.flow-picker-item').forEach(function(item) {
      item.addEventListener('click', function() {
        var blockType = item.getAttribute('data-block-type');
        pickerSelect(blockType);
      });
    });

    // Highlight first item
    var firstItem = pickerEl.querySelector('.flow-picker-item');
    if (firstItem) firstItem.classList.add('flow-picker-item-highlighted');

    var handler = function(e) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        var items = pickerEl.querySelectorAll('.flow-picker-item');
        var currentIdx = -1;
        items.forEach(function(item, idx) {
          if (item.classList.contains('flow-picker-item-highlighted')) currentIdx = idx;
        });
        items.forEach(function(item) { item.classList.remove('flow-picker-item-highlighted'); });
        if (e.key === 'ArrowDown') {
          currentIdx = (currentIdx + 1) % items.length;
        } else {
          currentIdx = (currentIdx - 1 + items.length) % items.length;
        }
        if (items[currentIdx]) items[currentIdx].classList.add('flow-picker-item-highlighted');
      } else if (e.key === 'Enter') {
        e.preventDefault();
        var highlighted = pickerEl.querySelector('.flow-picker-item-highlighted');
        if (highlighted) {
          var blockType = highlighted.getAttribute('data-block-type');
          pickerSelect(blockType);
        }
      } else if (e.key === 'Escape') {
        e.preventDefault();
        closePicker();
      }
    };

    pickerEl._keydownHandler = handler;
    document.addEventListener('keydown', handler);
  }

  function uploadImageAndInsert() {
    var input = document.createElement('input');
    input.type = 'file';
    input.accept = 'image/jpeg,image/png,image/webp,image/gif';
    input.style.display = 'none';
    document.body.appendChild(input);
    input.addEventListener('change', function() {
      var file = input.files[0];
      if (!file) { document.body.removeChild(input); return; }

      setStatus('saving', 'Uploading image\u2026');
      var formData = new FormData();
      formData.append('csrf_token', getCSRFToken());
      formData.append('file', file);

      fetch('/admin/uploads', {
        method: 'POST',
        body: formData
      }).then(function(resp) {
        if (!resp.ok) {
          return resp.text().then(function(text) { throw new Error(text); });
        }
        return resp.json();
      }).then(function(data) {
        var defaultData = { src: data.path, alt: '', title: '', caption: '', decorative: false };
        var newBlock = { id: crypto.randomUUID(), type: 'image' };
        for (var key in defaultData) {
          newBlock[key] = defaultData[key];
        }
        var gapIndex = pickerGapIndex >= 0 ? pickerGapIndex : blocks.length;
        blocks.splice(gapIndex, 0, { id: newBlock.id, type: 'image', data: newBlock });
        hasChanges = true;
        render();
        scheduleSave();
        setStatus('saved', 'Image uploaded');
      }).catch(function(err) {
        setStatus('error', 'Upload failed: ' + err.message);
      }).finally(function() {
        document.body.removeChild(input);
      });
    });
    input.click();
  }

  function pickerSelect(blockType) {
    if (blockType === 'image') {
      // Image requires file upload before inserting the block
      closePicker();
      uploadImageAndInsert();
      return;
    }
    if (pickerReplaceBlockId) {
      convertBlock(pickerReplaceBlockId, blockType);
    } else if (pickerGapIndex >= 0) {
      insertBlockAt(pickerGapIndex, blockType);
    }
    closePicker();
  }

  function insertBlockAt(gapIndex, type) {
    var defaultData = getDefaultData(type);
    var newBlock = { id: crypto.randomUUID(), type: type };
    for (var key in defaultData) {
      newBlock[key] = defaultData[key];
    }

    blocks.splice(gapIndex, 0, { id: newBlock.id, type: type, data: newBlock });
    scheduleSave();
    render();

    focusBlock(newBlock.id);
  }

  function convertBlock(blockId, targetType) {
    var blockIdx = findBlockIndex(blockId);
    if (blockIdx < 0) return;

    var block = blocks[blockIdx];
    var losses = blockUtils.computeLoss(block, targetType);

    var targetLabel = blockDisplayLabel(targetType);

    if (losses.length > 0) {
      showRecoveryStrip(block, blockUtils.lossMessage(targetLabel, losses), blockIdx);
    }

    var plainText = blockUtils.extractPlainText(block);

    var defaultData = getDefaultData(targetType);
    var newData = { id: blockId, type: targetType };
    for (var key in defaultData) {
      newData[key] = defaultData[key];
    }

    switch (targetType) {
      case 'rich_text':
        if (block.type === 'rich_text') {
          newData.html = block.data.html || '';
        } else if (block.type === 'heading' || block.type === 'quote') {
          newData.html = '<p>' + escapeHtml(plainText) + '</p>';
        }
        break;
      case 'heading':
        newData.text = plainText;
        break;
      case 'quote':
        newData.text = plainText;
        break;
    }

    blocks[blockIdx] = { id: blockId, type: targetType, data: newData };
    hasChanges = true;
    scheduleSave();
    render();
    focusBlock(blockId);
  }

  function getDefaultData(type) {
    for (var i = 0; i < pickerTypes.length; i++) {
      if (pickerTypes[i].type === type) {
        return pickerTypes[i].defaultData();
      }
    }
    return {};
  }

  function focusBlock(blockId) {
    var blockEl = mountEl.querySelector('[data-block-id="' + blockId + '"]');
    if (!blockEl) return;
    var editable = blockEl.querySelector('[contenteditable="true"]');
    if (editable) {
      editable.focus();
      var range = document.createRange();
      range.selectNodeContents(editable);
      range.collapse(false);
      var sel = window.getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
    }
  }

  function closePicker() {
    pickerActive = false;
    pickerGapIndex = -1;
    pickerReplaceBlockId = null;

    var pickerEl = mountEl.querySelector('.flow-picker');
    if (pickerEl) {
      if (pickerEl._keydownHandler) {
        document.removeEventListener('keydown', pickerEl._keydownHandler);
      }
      pickerEl.remove();
    }
  }

  function replaceBlockImage(blockId) {
    var input = document.createElement('input');
    input.type = 'file';
    input.accept = 'image/jpeg,image/png,image/webp,image/gif';
    input.style.display = 'none';
    document.body.appendChild(input);
    input.addEventListener('change', function() {
      var file = input.files[0];
      if (!file) {
        document.body.removeChild(input);
        return;
      }
      setStatus('saving', 'Uploading image\u2026');
      var formData = new FormData();
      formData.append('csrf_token', getCSRFToken());
      formData.append('file', file);
      fetch('/admin/uploads', {
        method: 'POST',
        body: formData
      }).then(function(resp) {
        if (!resp.ok) {
          return resp.text().then(function(text) { throw new Error(text); });
        }
        return resp.json();
      }).then(function(data) {
        var idx = findBlockIndex(blockId);
        if (idx >= 0) {
          blocks[idx].data.src = data.path;
          blocks[idx].data.alt = '';
          blocks[idx].data.decorative = false;
          hasChanges = true;
          render();
          scheduleSave();
          setStatus('saved', 'Image replaced');
        }
      }).catch(function(err) {
        setStatus('error', 'Upload failed: ' + err.message);
      }).finally(function() {
        document.body.removeChild(input);
      });
    });
    input.click();
  }

  function initToolbar() {
    if (toolbarEl) return;
    toolbarEl = document.createElement('div');
    toolbarEl.id = 'flow-floating-toolbar';
    toolbarEl.className = 'flow-toolbar fixed z-50 bg-white border border-gray-300 rounded-md shadow-lg px-1 py-1 flex gap-0.5';
    toolbarEl.style.display = 'none';
    toolbarEl.innerHTML =
      '<button type="button" class="flow-toolbar-btn px-2 py-1 text-sm font-bold hover:bg-gray-100 rounded cursor-pointer" data-cmd="bold" title="Bold">B</button>' +
      '<button type="button" class="flow-toolbar-btn px-2 py-1 text-sm italic hover:bg-gray-100 rounded cursor-pointer" data-cmd="italic" title="Italic">I</button>' +
      '<button type="button" class="flow-toolbar-btn px-2 py-1 text-sm hover:bg-gray-100 rounded cursor-pointer line-through" data-cmd="strikeThrough" title="Strikethrough">S</button>' +
      '<span class="w-px bg-gray-200 mx-0.5 self-stretch"></span>' +
      '<button type="button" class="flow-toolbar-btn px-2 py-1 text-sm hover:bg-gray-100 rounded cursor-pointer" data-cmd="createLink" title="Link">\u2197</button>' +
      '<span class="w-px bg-gray-200 mx-0.5 self-stretch"></span>' +
      '<button type="button" class="flow-toolbar-btn px-2 py-1 text-sm hover:bg-gray-100 rounded cursor-pointer" data-cmd="insertUnorderedList" title="Bullet list">\u2022</button>' +
      '<button type="button" class="flow-toolbar-btn px-2 py-1 text-sm hover:bg-gray-100 rounded cursor-pointer" data-cmd="insertOrderedList" title="Numbered list">1.</button>';

    document.body.appendChild(toolbarEl);

    toolbarEl.addEventListener('mousedown', function(e) {
      e.preventDefault();
    });

    toolbarEl.addEventListener('click', function(e) {
      var btn = e.target.closest('.flow-toolbar-btn');
      if (!btn) return;
      var cmd = btn.getAttribute('data-cmd');

      if (savedRange) {
        var sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(savedRange);
      }

      if (cmd === 'createLink') {
        var url = prompt('Enter link URL:', 'https://');
        if (url && url.trim()) {
          document.execCommand('createLink', false, url.trim());
        }
      } else {
        document.execCommand(cmd, false, null);
      }

      scheduleSave();
      hideToolbar();
    });
  }

  function showToolbar() {
    if (!toolbarEl) return;
    toolbarEl.style.display = 'flex';
  }

  function hideToolbar() {
    if (!toolbarEl) return;
    toolbarEl.style.display = 'none';
    savedRange = null;
  }

  function positionToolbar(range) {
    if (!toolbarEl || !range) return;
    var rect = range.getBoundingClientRect();
    if (!rect || rect.width === 0) return;
    toolbarEl.style.left = Math.max(8, rect.left + rect.width / 2 - toolbarEl.offsetWidth / 2) + 'px';
    toolbarEl.style.top = Math.max(8, rect.top - toolbarEl.offsetHeight - 8) + 'px';
  }

  function getRichTextBlock(el) {
    while (el) {
      if (el.classList && el.classList.contains('flow-rich-text')) return el;
      el = el.parentElement;
    }
    return null;
  }

  function onSelectionChange() {
    if (!toolbarEl) return;
    var sel = window.getSelection();
    if (!sel || sel.isCollapsed || sel.rangeCount === 0) {
      hideToolbar();
      return;
    }
    var range = sel.getRangeAt(0);
    var rtEl = getRichTextBlock(range.commonAncestorContainer);
    if (!rtEl) {
      hideToolbar();
      return;
    }
    var text = sel.toString().trim();
    if (!text) {
      hideToolbar();
      return;
    }
    savedRange = range.cloneRange();
    showToolbar();
    positionToolbar(range);
  }

  function reorderBlock(blockId, targetGapIndex) {
    var currentIdx = findBlockIndex(blockId);
    if (currentIdx < 0) return;
    if (targetGapIndex === currentIdx || targetGapIndex === currentIdx + 1) return;
    var block = blocks[currentIdx];
    blocks.splice(currentIdx, 1);
    var insertIdx = targetGapIndex > currentIdx ? targetGapIndex - 1 : targetGapIndex;
    blocks.splice(insertIdx, 0, block);
    hasChanges = true;
    render();
    focusBlockContent(blockId);
    scheduleSave();
  }

  function onHandleDragStart(e) {
    dragBlockId = e.target.getAttribute('data-block-id');
    e.dataTransfer.setData('text/plain', dragBlockId);
    e.dataTransfer.effectAllowed = 'move';
    var blockEl = mountEl.querySelector('.flow-block[data-block-id="' + dragBlockId + '"]');
    if (blockEl) blockEl.classList.add('drag-source');
  }

  function onGapDragOver(e) {
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    e.currentTarget.classList.add('drop-active');
  }

  function onGapDragLeave(e) {
    e.currentTarget.classList.remove('drop-active');
  }

  function onGapDrop(e) {
    e.preventDefault();
    e.currentTarget.classList.remove('drop-active');
    var blockId = e.dataTransfer.getData('text/plain');
    var gapIndex = parseInt(e.currentTarget.getAttribute('data-gap-index'), 10);
    if (blockId && !isNaN(gapIndex)) {
      reorderBlock(blockId, gapIndex);
    }
    clearDragStyles();
  }

  function clearDragStyles() {
    mountEl.querySelectorAll('.flow-block.drag-source').forEach(function(el) { el.classList.remove('drag-source'); });
    mountEl.querySelectorAll('.flow-gap.drop-active').forEach(function(el) { el.classList.remove('drop-active'); });
    dragBlockId = null;
  }

  function onBlockTouchStart(e) {
    var blockEl = e.currentTarget;
    var blockId = blockEl.getAttribute('data-block-id');
    var editable = blockEl.querySelector('[contenteditable="true"]');
    if (editable && document.activeElement === editable) return;
    var touch = e.touches[0];
    touchState = {
      blockId: blockId,
      blockEl: blockEl,
      startX: touch.clientX,
      startY: touch.clientY,
      dragging: false,
      timer: setTimeout(function() {
        if (!touchState || touchState.dragging) return;
        touchState.dragging = true;
        touchState.blockEl.classList.add('dragging');
        if (navigator.vibrate) navigator.vibrate(15);
      }, 350)
    };
  }

  function onBlockTouchMove(e) {
    if (!touchState || touchState.blockId === null) return;
    var touch = e.touches[0];
    var dx = touch.clientX - touchState.startX;
    var dy = touch.clientY - touchState.startY;
    var dist = Math.sqrt(dx * dx + dy * dy);

    if (!touchState.dragging) {
      if (dist > 8) {
        clearTouchState();
      }
      return;
    }

    e.preventDefault();
    var gaps = mountEl.querySelectorAll('.flow-gap');
    var touchY = touch.clientY;
    var nearestGap = null;
    var nearestDist = Infinity;
    gaps.forEach(function(gap) {
      var rect = gap.getBoundingClientRect();
      var gapCenterY = rect.top + rect.height / 2;
      var d = Math.abs(touchY - gapCenterY);
      if (d < nearestDist) {
        nearestDist = d;
        nearestGap = gap;
      }
    });
    mountEl.querySelectorAll('.flow-gap.drop-active').forEach(function(g) { g.classList.remove('drop-active'); });
    if (nearestGap) nearestGap.classList.add('drop-active');
    touchState.targetGapIndex = nearestGap ? parseInt(nearestGap.getAttribute('data-gap-index'), 10) : -1;
  }

  function onBlockTouchEnd(e) {
    if (!touchState) return;
    if (touchState.dragging && touchState.targetGapIndex >= 0) {
      reorderBlock(touchState.blockId, touchState.targetGapIndex);
    }
    clearTouchState();
  }

  function clearTouchState() {
    if (!touchState) return;
    if (touchState.timer) clearTimeout(touchState.timer);
    mountEl.querySelectorAll('.flow-block.dragging').forEach(function(el) { el.classList.remove('dragging'); });
    mountEl.querySelectorAll('.flow-gap.drop-active').forEach(function(el) { el.classList.remove('drop-active'); });
    touchState = null;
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
          var srcInput = blockEl.querySelector('.flow-img-src');
          var altInput = blockEl.querySelector('.flow-img-alt');
          var decCheck = blockEl.querySelector('.flow-img-decorative');
          var capInput = blockEl.querySelector('.flow-img-caption');
          data.src = srcInput ? srcInput.value : '';
          data.alt = altInput ? altInput.value : '';
          data.decorative = decCheck ? decCheck.checked : false;
          data.caption = capInput ? capInput.value : '';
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
      var url = autosaveUrl;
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

  document.addEventListener('selectionchange', onSelectionChange);

  document.addEventListener('mousedown', function(e) {
    if (toolbarEl && !toolbarEl.contains(e.target)) {
      hideToolbar();
    }
  });

  window.addEventListener('pagehide', function() {
    if (!hasChanges || frozen) return;
    var docObj = buildDocument();
    var bodyObj = { document: docObj, rev: rev };
    var csrf = getCSRFToken();
    var url = autosaveUrl;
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