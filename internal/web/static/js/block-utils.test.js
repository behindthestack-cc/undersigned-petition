'use strict';

var utils = require('./block-utils.js');
var assert = require('node:assert/strict');
var test = require('node:test');

test('computeLoss: Heading to Text is lossless', function() {
  var block = { type: 'heading', data: { text: 'Hello', level: 2 } };
  var losses = utils.computeLoss(block, 'rich_text');
  assert.deepEqual(losses, []);
});

test('computeLoss: Text to Heading over unformatted text is lossless', function() {
  var block = { type: 'rich_text', data: { html: '<p>Hello world</p>' } };
  var losses = utils.computeLoss(block, 'heading');
  assert.deepEqual(losses, []);
});

test('computeLoss: Text to Heading over formatted text loses formatting', function() {
  var block = { type: 'rich_text', data: { html: '<p>Hello <a href="/">link</a></p>' } };
  var losses = utils.computeLoss(block, 'heading');
  assert.deepEqual(losses, ['formatting']);
});

test('computeLoss: Text to Heading over text with bold loses formatting', function() {
  var block = { type: 'rich_text', data: { html: '<p><strong>Bold text</strong></p>' } };
  var losses = utils.computeLoss(block, 'heading');
  assert.deepEqual(losses, ['formatting']);
});

test('computeLoss: Text to Heading over text with italic loses formatting', function() {
  var block = { type: 'rich_text', data: { html: '<p><em>Italic text</em></p>' } };
  var losses = utils.computeLoss(block, 'heading');
  assert.deepEqual(losses, ['formatting']);
});

test('computeLoss: Text to Heading over text with list loses formatting', function() {
  var block = { type: 'rich_text', data: { html: '<ul><li>item</li></ul>' } };
  var losses = utils.computeLoss(block, 'heading');
  assert.deepEqual(losses, ['formatting']);
});

test('computeLoss: Text to Quote over formatted text loses formatting', function() {
  var block = { type: 'rich_text', data: { html: '<p>Hello <strong>world</strong></p>' } };
  var losses = utils.computeLoss(block, 'quote');
  assert.deepEqual(losses, ['formatting']);
});

test('computeLoss: Text to Quote over unformatted text is lossless', function() {
  var block = { type: 'rich_text', data: { html: '<p>Just text</p>' } };
  var losses = utils.computeLoss(block, 'quote');
  assert.deepEqual(losses, []);
});

test('computeLoss: Quote to Text drops attribution', function() {
  var block = { type: 'quote', data: { text: 'Quote text', attribution: 'Author Name' } };
  var losses = utils.computeLoss(block, 'rich_text');
  assert.deepEqual(losses, ['attribution']);
});

test('computeLoss: Quote to Heading drops attribution', function() {
  var block = { type: 'quote', data: { text: 'Quote text', attribution: 'Author Name' } };
  var losses = utils.computeLoss(block, 'heading');
  assert.deepEqual(losses, ['attribution']);
});

test('computeLoss: Quote with empty attribution to Text is lossless', function() {
  var block = { type: 'quote', data: { text: 'Quote text', attribution: '' } };
  var losses = utils.computeLoss(block, 'rich_text');
  assert.deepEqual(losses, []);
});

test('computeLoss: Quote with whitespace-only attribution to Text is lossless', function() {
  var block = { type: 'quote', data: { text: 'Quote text', attribution: '   ' } };
  var losses = utils.computeLoss(block, 'rich_text');
  assert.deepEqual(losses, []);
});

test('computeLoss: Text with both formatting and Quote attribution', function() {
  var block = { type: 'quote', data: { text: 'Q with <strong>bold</strong>', attribution: 'Author' } };
  var losses = utils.computeLoss(block, 'rich_text');
  assert.deepEqual(losses, ['attribution']);
});

test('computeLoss: Empty block returns no loss', function() {
  var block = null;
  assert.deepEqual(utils.computeLoss(block, 'rich_text'), []);
});

test('computeLoss: Image block returns no loss (no conversion possible)', function() {
  var block = { type: 'image', data: { src: '/img.jpg' } };
  assert.deepEqual(utils.computeLoss(block, 'rich_text'), []);
});

test('extractPlainText: extracts from rich_text', function() {
  var block = { type: 'rich_text', data: { html: '<p>Hello <strong>world</strong></p>' } };
  assert.equal(utils.extractPlainText(block), 'Hello world');
});

test('extractPlainText: extracts from heading', function() {
  var block = { type: 'heading', data: { text: 'Heading text', level: 2 } };
  assert.equal(utils.extractPlainText(block), 'Heading text');
});

test('extractPlainText: extracts from quote', function() {
  var block = { type: 'quote', data: { text: 'Quote text', attribution: 'Author' } };
  assert.equal(utils.extractPlainText(block), 'Quote text');
});

test('extractPlainText: null block returns empty', function() {
  assert.equal(utils.extractPlainText(null), '');
});

test('lossMessage: formatting lost', function() {
  var msg = utils.lossMessage('Heading', ['formatting']);
  assert.ok(msg.indexOf('formatting lost') >= 0);
  assert.ok(msg.indexOf('Heading') >= 0);
});

test('lossMessage: attribution dropped', function() {
  var msg = utils.lossMessage('Text', ['attribution']);
  assert.ok(msg.indexOf('attribution dropped') >= 0);
  assert.ok(msg.indexOf('Text') >= 0);
});

test('lossMessage: both formatting and attribution', function() {
  var msg = utils.lossMessage('Text', ['formatting', 'attribution']);
  assert.ok(msg.indexOf('formatting lost') >= 0);
  assert.ok(msg.indexOf('attribution dropped') >= 0);
});

test('canConvert: rich_text is convertible', function() {
  assert.equal(utils.canConvert('rich_text'), true);
});

test('canConvert: heading is convertible', function() {
  assert.equal(utils.canConvert('heading'), true);
});

test('canConvert: quote is convertible', function() {
  assert.equal(utils.canConvert('quote'), true);
});

test('canConvert: image is NOT convertible', function() {
  assert.equal(utils.canConvert('image'), false);
});

test('hasFormatting: link returns true', function() {
  assert.equal(utils.hasFormatting('<p>text <a href="/">link</a></p>'), true);
});

test('hasFormatting: bold returns true', function() {
  assert.equal(utils.hasFormatting('<p><strong>bold</strong></p>'), true);
});

test('hasFormatting: italic returns true', function() {
  assert.equal(utils.hasFormatting('<p><em>italic</em></p>'), true);
});

test('hasFormatting: list returns true', function() {
  assert.equal(utils.hasFormatting('<ul><li>item</li></ul>'), true);
});

test('hasFormatting: plain p tag is false', function() {
  assert.equal(utils.hasFormatting('<p>Hello world</p>'), false);
});

test('hasFormatting: div is false', function() {
  assert.equal(utils.hasFormatting('<div>text</div>'), false);
});

test('hasFormatting: br is false', function() {
  assert.equal(utils.hasFormatting('<p>line1<br>line2</p>'), false);
});

test('hasFormatting: empty string is false', function() {
  assert.equal(utils.hasFormatting(''), false);
});

test('stripHtml: strips all tags', function() {
  assert.equal(utils.stripHtml('<p>Hello <strong>world</strong></p>'), 'Hello world');
});

test('stripHtml: empty string', function() {
  assert.equal(utils.stripHtml(''), '');
});