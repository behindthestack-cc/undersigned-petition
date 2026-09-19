(function(global) {
  'use strict';

  function escapeHtml(s) {
    if (!s) return '';
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function unescapeHtml(s) {
    if (!s) return '';
    return s.replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, '&');
  }

  function getInnerText(node) {
    if (node.type === 'text') return node.text;
    var out = '';
    for (var i = 0; i < (node.children || []).length; i++) {
      out += getInnerText(node.children[i]);
    }
    return out;
  }

  function getInnerHTML(node) {
    if (node.type === 'text') return escapeHtml(node.text);
    var out = '';
    for (var i = 0; i < (node.children || []).length; i++) {
      out += serializeNode(node.children[i]);
    }
    return out;
  }

  function serializeNode(node) {
    if (node.type === 'text') return escapeHtml(node.text);
    var attrs = '';
    for (var key in node.attrs) {
      if (Object.prototype.hasOwnProperty.call(node.attrs, key)) {
        attrs += ' ' + key + '="' + escapeHtml(node.attrs[key]) + '"';
      }
    }
    if (node.voidElement) {
      return '<' + node.tag + attrs + '>';
    }
    return '<' + node.tag + attrs + '>' + getInnerHTML(node) + '</' + node.tag + '>';
  }

  var blockContainers = { p: true, div: true, h1: true, h2: true, h3: true, h4: true, h5: true, h6: true, blockquote: true,
    ul: true, ol: true, li: true, pre: true, table: true, hr: true, figure: true, section: true, article: true,
    nav: true, aside: true, header: true, footer: true, main: true, address: true, dl: true, dt: true, dd: true,
    form: true, fieldset: true, details: true, figcaption: true };

  var inlineElements = { b: true, i: true, strong: true, em: true, a: true, span: true, u: true, s: true, strike: true,
    del: true, ins: true, sub: true, sup: true, small: true, mark: true, code: true, br: true, img: true, abbr: true,
    cite: true, dfn: true, kbd: true, q: true, samp: true, time: true, var: true, wbr: true, tt: true };

  var voidElements = { br: true, hr: true, img: true, input: true, meta: true, link: true, area: true, base: true,
    col: true, embed: true, source: true, track: true, wbr: true };

  function isBlockTag(tag) {
    return !!blockContainers[tag];
  }

  function isInlineTag(tag) {
    return !!inlineElements[tag];
  }

  function tokenize(html) {
    var tokens = [];
    var i = 0;

    while (i < html.length) {
      if (html[i] === '<') {
        var closeBracket = html.indexOf('>', i);
        if (closeBracket === -1) break;

        var tagStr = html.substring(i + 1, closeBracket).trim();

        if (tagStr[0] === '/') {
          var tagName = tagStr.substring(1).split(/[\s>]/)[0].toLowerCase();
          tokens.push({ type: 'close', tag: tagName, raw: html.substring(i, closeBracket + 1) });
        } else if (tagStr[tagStr.length - 1] === '/') {
          var selfClosing = tagStr.substring(0, tagStr.length - 1).trim();
          var parts = selfClosing.split(/\s+/);
          var tagName = parts[0].toLowerCase();
          var attrs = {};
          for (var a = 1; a < parts.length; a++) {
            var eqIdx = parts[a].indexOf('=');
            if (eqIdx !== -1) {
              var aname = parts[a].substring(0, eqIdx);
              var avalue = parts[a].substring(eqIdx + 1).replace(/^["']|["']$/g, '');
              attrs[aname] = avalue;
            } else {
              attrs[parts[a]] = '';
            }
          }
          tokens.push({ type: 'void', tag: tagName, attrs: attrs });
        } else {
          var tagNameEnd = tagStr.indexOf(' ');
          var tagName, attrStr;
          if (tagNameEnd === -1) {
            tagName = tagStr;
            attrStr = '';
          } else {
            tagName = tagStr.substring(0, tagNameEnd);
            attrStr = tagStr.substring(tagNameEnd + 1);
          }
          tagName = tagName.toLowerCase();

          var attrs = {};
          if (attrStr) {
            var attrRegex = /([\w-]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+)))?/g;
            var m;
            while ((m = attrRegex.exec(attrStr)) !== null) {
              attrs[m[1]] = m[2] !== undefined ? m[2] : (m[3] !== undefined ? m[3] : (m[4] !== undefined ? m[4] : ''));
            }
          }

          tokens.push({ type: 'open', tag: tagName, attrs: attrs });
        }

        i = closeBracket + 1;
      } else {
        var textEnd = html.indexOf('<', i);
        if (textEnd === -1) textEnd = html.length;
        var text = html.substring(i, textEnd);
        if (text) {
          tokens.push({ type: 'text', text: text });
        }
        i = textEnd;
      }
    }

    return tokens;
  }

  function parse(tokens) {
    var root = { type: 'root', children: [] };
    var stack = [root];

    for (var i = 0; i < tokens.length; i++) {
      var tok = tokens[i];
      if (tok.type === 'text') {
        if (tok.text.trim() || stack.length > 0) {
          stack[stack.length - 1].children.push({ type: 'text', text: tok.text });
        }
      } else if (tok.type === 'open') {
        var node = { type: 'element', tag: tok.tag, attrs: tok.attrs || {}, children: [] };
        stack[stack.length - 1].children.push(node);
        if (!voidElements[tok.tag]) {
          stack.push(node);
        }
      } else if (tok.type === 'void') {
        stack[stack.length - 1].children.push({ type: 'element', tag: tok.tag, attrs: tok.attrs || {}, children: [],
          voidElement: true });
      } else if (tok.type === 'close') {
        if (stack.length > 1) {
          var top = stack[stack.length - 1];
          if (top.tag === tok.tag) {
            stack.pop();
          }
        }
      }
    }

    return root;
  }

  function parseHTML(html) {
    if (!html) return { type: 'root', children: [] };
    var tokens = tokenize(html);
    return parse(tokens);
  }

  function getTopLevelElements(doc) {
    return doc.children || [];
  }

  function getCiteAttribution(blockquoteNode) {
    for (var i = 0; i < (blockquoteNode.children || []).length; i++) {
      var child = blockquoteNode.children[i];
      if (child.type === 'element' && (child.tag === 'cite' || child.tag === 'footer')) {
        return getInnerHTML(child);
      }
    }
    return '';
  }

  function elementToBlock(el) {
    var tag = el.tag;
    var inner = getInnerHTML(el);

    if (tag === 'img') {
      return null;
    }

    if (tag === 'h1' || tag === 'h2') {
      return { type: 'heading', data: { text: getInnerText(el), level: 2 } };
    }

    if (tag === 'h3' || tag === 'h4' || tag === 'h5' || tag === 'h6') {
      return { type: 'heading', data: { text: getInnerText(el), level: 3 } };
    }

    if (tag === 'blockquote') {
      var attribution = getCiteAttribution(el);
      var quoteHtml = inner;
      if (attribution) {
        var attrTag = '<cite>';
        var citeIdx = quoteHtml.indexOf(attrTag);
        if (citeIdx !== -1) {
          var closeCite = quoteHtml.indexOf('</cite>', citeIdx);
          if (closeCite !== -1) {
            quoteHtml = quoteHtml.substring(0, citeIdx) + quoteHtml.substring(closeCite + 7);
          }
        }
        var footerTag = '<footer>';
        var footerIdx = quoteHtml.indexOf(footerTag);
        if (footerIdx !== -1) {
          var closeFooter = quoteHtml.indexOf('</footer>', footerIdx);
          if (closeFooter !== -1) {
            quoteHtml = quoteHtml.substring(0, footerIdx) + quoteHtml.substring(closeFooter + 8);
          }
        }
      }
      return { type: 'quote', data: { text: unescapeHtml(getInnerText(el)).trim(), attribution: attribution ? unescapeHtml(getInnerText({ children: el.children })).trim() : '' } };
    }

    if (tag === 'p' || tag === 'ul' || tag === 'ol') {
      return { type: 'rich_text', data: { html: inner } };
    }

    var text = getInnerText(el).trim();
    if (text) {
      return { type: 'rich_text', data: { html: escapeHtml(text) } };
    }

    if (tag === 'br' || tag === 'hr') {
      return null;
    }

    return { type: 'rich_text', data: { html: inner || escapeHtml(text) } };
  }

  function parsePastedHTML(html) {
    if (!html) return { blocks: [], imagesSkipped: 0 };

    var doc = parseHTML(html);
    var topLevel = getTopLevelElements(doc);
    var blocks = [];
    var imagesSkipped = 0;

    for (var i = 0; i < topLevel.length; i++) {
      var el = topLevel[i];

      if (el.type === 'element' && el.tag === 'img') {
        imagesSkipped++;
        continue;
      }

      if (el.type === 'element') {
        var block = elementToBlock(el);
        if (block) {
          block.id = crypto.randomUUID();
          blocks.push(block);
        }
      } else if (el.type === 'text') {
        var text = el.text.trim();
        if (text) {
          blocks.push({
            id: crypto.randomUUID(),
            type: 'rich_text',
            data: { html: escapeHtml(text) }
          });
        }
      }
    }

    if (blocks.length === 0 && imagesSkipped > 0) {
      blocks.push({
        id: crypto.randomUUID(),
        type: 'rich_text',
        data: { html: '' }
      });
    }

    return { blocks: blocks, imagesSkipped: imagesSkipped };
  }

  function splitAtCaret(blocks, blockIndex, caretOffset, pastedBlocks) {
    if (blockIndex < 0 || blockIndex >= blocks.length) return { blocks: blocks, insertedAt: -1 };

    var host = blocks[blockIndex];
    if (host.type !== 'rich_text') return { blocks: blocks, insertedAt: -1 };

    var html = host.data.html || '';
    var textContent = html.replace(/<[^>]*>/g, '');

    var prefixHtml = '';
    var suffixHtml = '';

    if (caretOffset > 0 && caretOffset < textContent.length) {
      var textBefore = textContent.substring(0, caretOffset);
      var textAfter = textContent.substring(caretOffset);
      prefixHtml = escapeHtml(textBefore);
      suffixHtml = escapeHtml(textAfter);
    } else if (caretOffset <= 0) {
      prefixHtml = '';
      suffixHtml = html;
    } else {
      prefixHtml = html;
      suffixHtml = '';
    }

    var newBlocks = [];
    for (var i = 0; i < blockIndex; i++) {
      newBlocks.push(blocks[i]);
    }

    var insertionIndex = blockIndex;

    if (prefixHtml) {
      newBlocks.push({
        id: crypto.randomUUID(),
        type: 'rich_text',
        data: { html: prefixHtml }
      });
      insertionIndex++;
    }

    for (var p = 0; p < pastedBlocks.length; p++) {
      newBlocks.push({
        id: pastedBlocks[p].id,
        type: pastedBlocks[p].type,
        data: JSON.parse(JSON.stringify(pastedBlocks[p].data))
      });
    }

    if (suffixHtml) {
      newBlocks.push({
        id: crypto.randomUUID(),
        type: 'rich_text',
        data: { html: suffixHtml }
      });
    }

    for (var j = blockIndex + 1; j < blocks.length; j++) {
      newBlocks.push(blocks[j]);
    }

    return { blocks: newBlocks, insertedAt: insertionIndex };
  }

  function flattenToPlainText(html) {
    if (!html) return '';
    var text = html.replace(/<[^>]*>/g, '');
    text = unescapeHtml(text);
    text = text.replace(/\s+/g, ' ');
    return text.trim();
  }

  var PasteSplitter = {
    parsePastedHTML: parsePastedHTML,
    splitAtCaret: splitAtCaret,
    flattenToPlainText: flattenToPlainText,
    parseHTML: parseHTML,
    elementToBlock: elementToBlock,
    getTopLevelElements: getTopLevelElements
  };

  if (typeof module === 'object' && module.exports) {
    module.exports = PasteSplitter;
  }
  if (typeof window !== 'undefined') {
    window.PasteSplitter = PasteSplitter;
  }
})(typeof globalThis !== 'undefined' ? globalThis : this);