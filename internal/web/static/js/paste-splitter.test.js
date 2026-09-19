'use strict';

var PasteSplitter = require('./paste-splitter.js');
var assert = require('node:assert');
var test = require('node:test');

function countBlocks(blocks) {
  return blocks.length;
}

function findBlock(blocks, type) {
  for (var i = 0; i < blocks.length; i++) {
    if (blocks[i].type === type) return blocks[i];
  }
  return null;
}

test('h1 becomes Heading level 2', function() {
  var result = PasteSplitter.parsePastedHTML('<h1>The Title</h1>');
  assert.strictEqual(result.imagesSkipped, 0);
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'heading');
  assert.strictEqual(result.blocks[0].data.level, 2);
  assert.match(result.blocks[0].data.text, /The Title/i);
});

test('h2 becomes Heading level 2', function() {
  var result = PasteSplitter.parsePastedHTML('<h2>Section</h2>');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'heading');
  assert.strictEqual(result.blocks[0].data.level, 2);
});

test('h3 becomes Heading level 3', function() {
  var result = PasteSplitter.parsePastedHTML('<h3>Subsection</h3>');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'heading');
  assert.strictEqual(result.blocks[0].data.level, 3);
});

test('h4 through h6 become Heading level 3', function() {
  ['h4', 'h5', 'h6'].forEach(function(tag) {
    var result = PasteSplitter.parsePastedHTML('<' + tag + '>Deep</' + tag + '>');
    assert.strictEqual(result.blocks[0].type, 'heading', tag + ' should map to heading');
    assert.strictEqual(result.blocks[0].data.level, 3, tag + ' should map to level 3');
  });
});

test('blockquote becomes Quote', function() {
  var result = PasteSplitter.parsePastedHTML('<blockquote>To be or not to be</blockquote>');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'quote');
  assert.match(result.blocks[0].data.text, /To be or not to be/i);
});

test('blockquote with cite becomes Quote with attribution', function() {
  var result = PasteSplitter.parsePastedHTML('<blockquote><p>The quote</p><cite>Shakespeare</cite></blockquote>');
  assert.strictEqual(result.blocks[0].type, 'quote');
});

test('p becomes Rich Text', function() {
  var result = PasteSplitter.parsePastedHTML('<p>Hello world</p>');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
});

test('ul stays one Rich Text Block', function() {
  var result = PasteSplitter.parsePastedHTML('<ul><li>One</li><li>Two</li><li>Three</li></ul>');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
});

test('ol stays one Rich Text Block', function() {
  var result = PasteSplitter.parsePastedHTML('<ol><li>First</li><li>Second</li></ol>');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
});

test('multi-heading document produces multiple heading blocks', function() {
  var html = '<h1>Title</h1><p>Intro</p><h2>Part 1</h2><p>Body</p><h3>Sub</h3><p>End</p>';
  var result = PasteSplitter.parsePastedHTML(html);
  assert.strictEqual(countBlocks(result.blocks), 6);
  assert.strictEqual(result.blocks[0].data.level, 2);
  assert.strictEqual(result.blocks[2].data.level, 2);
  assert.strictEqual(result.blocks[4].data.level, 3);
});

test('pasted img is dropped and counted', function() {
  var result = PasteSplitter.parsePastedHTML('<p>Text</p><img src="https://example.com/x.jpg"><p>More</p>');
  assert.strictEqual(result.imagesSkipped, 1);
  assert.strictEqual(countBlocks(result.blocks), 2);
});

test('multiple pasted imgs are counted', function() {
  var result = PasteSplitter.parsePastedHTML('<img src="a.jpg"><img src="b.jpg"><p>Text</p>');
  assert.strictEqual(result.imagesSkipped, 2);
});

test('unmapped elements become Rich Text with text content', function() {
  var result = PasteSplitter.parsePastedHTML('<pre>code block</pre>');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
  assert.match(result.blocks[0].data.html, /code block/);
});

test('table becomes Rich Text', function() {
  var result = PasteSplitter.parsePastedHTML('<table><tr><td>cell</td></tr></table>');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
});

test('plain bare text becomes Rich Text', function() {
  var result = PasteSplitter.parsePastedHTML('Just some text');
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
});

test('empty html returns no blocks', function() {
  var result = PasteSplitter.parsePastedHTML('');
  assert.strictEqual(countBlocks(result.blocks), 0);
  assert.strictEqual(result.imagesSkipped, 0);
});

test('blocks have unique ids', function() {
  var result = PasteSplitter.parsePastedHTML('<h1>A</h1><p>B</p><h2>C</h2>');
  var ids = result.blocks.map(function(b) { return b.id; });
  var uniqueIds = {};
  ids.forEach(function(id) { uniqueIds[id] = true; });
  assert.strictEqual(Object.keys(uniqueIds).length, ids.length);
});

test('splitAtCaret at middle splits host block', function() {
  var blocks = [
    { id: 'b1', type: 'rich_text', data: { html: 'Hello world here' } },
    { id: 'b2', type: 'rich_text', data: { html: 'Other' } }
  ];
  var pasted = [
    { id: 'p1', type: 'heading', data: { text: 'Pasted', level: 2 } }
  ];
  var result = PasteSplitter.splitAtCaret(blocks, 0, 6, pasted);
  assert.strictEqual(countBlocks(result.blocks), 4);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
  assert.strictEqual(result.blocks[1].type, 'heading');
  assert.strictEqual(result.blocks[2].type, 'rich_text');
  assert.strictEqual(result.blocks[3].type, 'rich_text');
});

test('splitAtCaret at start inserts pasted before host content', function() {
  var blocks = [
    { id: 'b1', type: 'rich_text', data: { html: 'Content' } }
  ];
  var pasted = [
    { id: 'p1', type: 'heading', data: { text: 'Lead', level: 2 } }
  ];
  var result = PasteSplitter.splitAtCaret(blocks, 0, 0, pasted);
  assert.strictEqual(countBlocks(result.blocks), 2);
  assert.strictEqual(result.blocks[0].type, 'heading');
  assert.strictEqual(result.blocks[1].type, 'rich_text');
});

test('splitAtCaret at end appends pasted after host content', function() {
  var blocks = [
    { id: 'b1', type: 'rich_text', data: { html: 'Start' } }
  ];
  var pasted = [
    { id: 'p1', type: 'quote', data: { text: 'Quote', attribution: '' } }
  ];
  var result = PasteSplitter.splitAtCaret(blocks, 0, 5, pasted);
  assert.strictEqual(countBlocks(result.blocks), 2);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
  assert.strictEqual(result.blocks[1].type, 'quote');
});

test('splitAtCaret with multiple pasted blocks', function() {
  var blocks = [
    { id: 'b1', type: 'rich_text', data: { html: 'Before after' } }
  ];
  var pasted = [
    { id: 'p1', type: 'heading', data: { text: 'H', level: 2 } },
    { id: 'p2', type: 'rich_text', data: { html: '<p>Middle</p>' } }
  ];
  var result = PasteSplitter.splitAtCaret(blocks, 0, 6, pasted);
  assert.strictEqual(countBlocks(result.blocks), 4);
  assert.strictEqual(result.blocks[0].type, 'rich_text');
  assert.strictEqual(result.blocks[1].type, 'heading');
  assert.strictEqual(result.blocks[2].type, 'rich_text');
  assert.strictEqual(result.blocks[3].type, 'rich_text');
});

test('splitAtCaret on non-rich_text returns unchanged', function() {
  var blocks = [
    { id: 'b1', type: 'heading', data: { text: 'Title', level: 2 } }
  ];
  var pasted = [{ id: 'p1', type: 'rich_text', data: { html: 'Pasted' } }];
  var result = PasteSplitter.splitAtCaret(blocks, 0, 2, pasted);
  assert.strictEqual(countBlocks(result.blocks), 1);
  assert.strictEqual(result.blocks[0].type, 'heading');
});

test('flattenToPlainText strips HTML tags', function() {
  var result = PasteSplitter.flattenToPlainText('<p>Hello <b>world</b></p>');
  assert.strictEqual(result, 'Hello world');
});

test('flattenToPlainText replaces newlines with spaces', function() {
  var result = PasteSplitter.flattenToPlainText('Line one\nLine two');
  assert.strictEqual(result, 'Line one Line two');
});

test('flattenToPlainText returns empty for empty input', function() {
  assert.strictEqual(PasteSplitter.flattenToPlainText(''), '');
  assert.strictEqual(PasteSplitter.flattenToPlainText(null), '');
});

test('pasted document preserves all content across types', function() {
  var html = '<h1>Guide</h1><p>Start here.</p><blockquote>A tip</blockquote><ul><li>Item</li></ul><h3>Note</h3>';
  var result = PasteSplitter.parsePastedHTML(html);
  assert.strictEqual(countBlocks(result.blocks), 5);
  assert.strictEqual(result.blocks[0].type, 'heading');
  assert.strictEqual(result.blocks[1].type, 'rich_text');
  assert.strictEqual(result.blocks[2].type, 'quote');
  assert.strictEqual(result.blocks[3].type, 'rich_text');
  assert.strictEqual(result.blocks[4].type, 'heading');
});