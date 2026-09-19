(function() {
  'use strict';

  var utils = {};

  utils.stripHtml = function(html) {
    if (!html) return '';
    return html.replace(/<[^>]*>/g, '');
  };

  utils.hasFormatting = function(html) {
    if (!html) return false;
    var stripped = html.replace(/<\/?(?:p|div|br)\s*\/?>/gi, '');
    return /<[^>]+>/.test(stripped);
  };

  utils.computeLoss = function(block, targetType) {
    if (!block) return [];
    var type = block.type;
    var data = block.data || {};
    var losses = [];

    if (type === 'rich_text' && (targetType === 'heading' || targetType === 'quote')) {
      var html = data.html || '';
      if (utils.hasFormatting(html)) {
        losses.push('formatting');
      }
    }

    if (type === 'quote' && targetType !== 'quote') {
      var attribution = data.attribution || '';
      if (attribution.trim()) {
        losses.push('attribution');
      }
    }

    return losses;
  };

  utils.extractPlainText = function(block) {
    if (!block) return '';
    var data = block.data || {};
    switch (block.type) {
      case 'rich_text':
        return utils.stripHtml(data.html || '');
      case 'heading':
        return data.text || '';
      case 'quote':
        return data.text || '';
      default:
        return '';
    }
  };

  utils.lossMessage = function(targetLabel, losses) {
    var parts = [];
    if (losses.indexOf('formatting') >= 0) parts.push('formatting lost');
    if (losses.indexOf('attribution') >= 0) parts.push('attribution dropped');
    return 'Converted to ' + targetLabel + ' \u2014 ' + parts.join(', ');
  };

  utils.canConvert = function(blockType) {
    return blockType === 'rich_text' || blockType === 'heading' || blockType === 'quote';
  };

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = utils;
  }
  if (typeof globalThis !== 'undefined') {
    globalThis.blockUtils = utils;
  }
})();