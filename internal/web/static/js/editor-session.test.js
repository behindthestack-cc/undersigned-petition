'use strict';

var EditorSession = require('./editor-session.js');
var assert = require('node:assert/strict');
var test = require('node:test');

function makeDeferred() {
  var resolve, reject;
  var promise = new Promise(function(res, rej) { resolve = res; reject = rej; });
  return { promise: promise, resolve: resolve, reject: reject };
}

function okResponse(rev, hash) {
  return { ok: true, status: 200, json: function() { return Promise.resolve({ rev: rev, hash: hash }); } };
}

function conflictResponse(rev, hash) {
  return { ok: false, status: 409, json: function() { return Promise.resolve({ rev: rev, hash: hash }); } };
}

function forbiddenResponse() {
  return { ok: false, status: 403 };
}

function tick() {
  return new Promise(function(resolve) { setTimeout(resolve, 0); });
}

test('settle: flush with nothing pending submits with the current rev, no save', async function() {
  var fetchCalls = 0;
  var session = EditorSession.create({
    rev: 5,
    hash: 'h0',
    autosaveUrl: '/admin/articles/1/autosave',
    fetch: function() { fetchCalls++; return Promise.resolve(okResponse(99, 'x')); },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return 'csrf'; }
  });

  var result = await session.settle('/admin/articles/1/publish');

  assert.equal(result.allowed, true);
  assert.equal(result.rev, 5);
  assert.equal(fetchCalls, 0);
});

test('settle: flush with a pending change saves once, then submits with the new rev', async function() {
  var fetchCalls = 0;
  var session = EditorSession.create({
    rev: 5,
    hash: 'h0',
    autosaveUrl: '/autosave',
    fetch: function() { fetchCalls++; return Promise.resolve(okResponse(6, 'h1')); },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: { a: 1 }, raw: '{"a":1}' }; },
    getCSRFToken: function() { return 'csrf'; }
  });

  session.noteChange();
  var result = await session.settle('/admin/articles/1/publish');

  assert.equal(fetchCalls, 1);
  assert.equal(result.allowed, true);
  assert.equal(result.rev, 6);
  assert.equal(session.getState().hasChanges, false);
});

test('settle: flush awaits an in-flight save, with no second save when nothing else changed', async function() {
  var d1 = makeDeferred();
  var fetchCalls = 0;
  var session = EditorSession.create({
    rev: 1,
    hash: 'h0',
    autosaveUrl: '/autosave',
    fetch: function() { fetchCalls++; return d1.promise; },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var p1 = session.settle('/admin/articles/1/publish');
  var p2 = session.settle('/admin/articles/1/publish');

  assert.equal(fetchCalls, 1);

  d1.resolve(okResponse(2, 'h1'));
  var r1 = await p1;
  var r2 = await p2;

  assert.equal(fetchCalls, 1);
  assert.deepEqual(r1, { allowed: true, rev: 2 });
  assert.deepEqual(r2, { allowed: true, rev: 2 });
});

test('settle: flush awaits an in-flight save, then saves again if a change arrived during the flight', async function() {
  var d1 = makeDeferred();
  var d2 = makeDeferred();
  var fetchCalls = 0;
  var session = EditorSession.create({
    rev: 1,
    hash: 'h0',
    autosaveUrl: '/autosave',
    fetch: function() {
      fetchCalls++;
      return fetchCalls === 1 ? d1.promise : d2.promise;
    },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var p1 = session.settle('/admin/articles/1/publish');
  assert.equal(fetchCalls, 1);

  session.noteChange();
  d1.resolve(okResponse(2, 'h1'));
  for (var i = 0; i < 10 && fetchCalls < 2; i++) {
    await tick();
  }

  assert.equal(fetchCalls, 2);
  d2.resolve(okResponse(3, 'h2'));

  var result = await p1;
  assert.equal(result.allowed, true);
  assert.equal(result.rev, 3);
  assert.equal(fetchCalls, 2);
});

test('settle: flush refuses while frozen, with no save attempted', async function() {
  var session = EditorSession.create({
    rev: 1,
    hash: 'h',
    autosaveUrl: '/autosave',
    frozen: true,
    fetch: function() { throw new Error('must not be called while frozen'); },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var result = await session.settle('/admin/articles/1/publish');

  assert.deepEqual(result, { allowed: false });
});

test('settle: flush whose save hits a real conflict freezes the editor and is refused', async function() {
  var session = EditorSession.create({
    rev: 1,
    hash: 'h',
    autosaveUrl: '/autosave',
    fetch: function() { return Promise.resolve(conflictResponse(9, 'server-hash')); },
    sha256: function() { return Promise.resolve('client-hash'); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var result = await session.settle('/admin/articles/1/publish');

  assert.deepEqual(result, { allowed: false });
  assert.equal(session.getState().frozen, true);
});

test('settle: flush whose save hits a self-recognised conflict adopts the rev and submits', async function() {
  var session = EditorSession.create({
    rev: 1,
    hash: 'h',
    autosaveUrl: '/autosave',
    fetch: function() { return Promise.resolve(conflictResponse(4, 'same-hash')); },
    sha256: function() { return Promise.resolve('same-hash'); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var result = await session.settle('/admin/articles/1/publish');

  assert.equal(result.allowed, true);
  assert.equal(result.rev, 4);
  assert.equal(session.getState().frozen, false);
});

test('settle: flush whose save hits a 403 freezes the editor and is refused', async function() {
  var session = EditorSession.create({
    rev: 1,
    hash: 'h',
    autosaveUrl: '/autosave',
    fetch: function() { return Promise.resolve(forbiddenResponse()); },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var result = await session.settle('/admin/articles/1/publish');

  assert.deepEqual(result, { allowed: false });
  assert.equal(session.getState().frozen, true);
});

test('settle: abandon on a Discard action sends no save and marks the page clean', async function() {
  var fetchCalls = 0;
  var session = EditorSession.create({
    rev: 1,
    hash: 'h',
    autosaveUrl: '/autosave',
    fetch: function() { fetchCalls++; return Promise.resolve(okResponse(2, 'h2')); },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var result = await session.settle('/admin/articles/1/discard');

  assert.equal(result.allowed, true);
  assert.equal(fetchCalls, 0);
  assert.equal(session.getState().hasChanges, false);

  session.flushOnUnload();
  assert.equal(fetchCalls, 0);
});

test('settleAndSubmit: writes only the rev into the form, then submits it', async function() {
  var submitted = false;
  var revInput = { value: '' };
  var bodyInput = { value: 'untouched' };
  var titleInput = { value: 'untouched' };
  var inputs = {
    'input[name="rev"]': revInput,
    '[name="body"]': bodyInput,
    '[name="title"]': titleInput
  };
  var form = {
    querySelector: function(sel) { return inputs[sel] || null; },
    submit: function() { submitted = true; }
  };

  var session = EditorSession.create({
    rev: 5,
    hash: 'h0',
    autosaveUrl: '/autosave',
    fetch: function() { return Promise.resolve(okResponse(6, 'h1')); },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: { a: 1 }, raw: '{"a":1}' }; },
    getCSRFToken: function() { return 'csrf'; }
  });

  session.noteChange();
  var result = await session.settleAndSubmit(form, '/admin/articles/1/publish');

  assert.equal(result.allowed, true);
  assert.equal(revInput.value, 6);
  assert.equal(bodyInput.value, 'untouched');
  assert.equal(titleInput.value, 'untouched');
  assert.equal(submitted, true);
});

test('settleAndSubmit: a refusal while frozen never submits the form', async function() {
  var submitted = false;
  var revInput = { value: '' };
  var form = {
    querySelector: function() { return revInput; },
    submit: function() { submitted = true; }
  };

  var session = EditorSession.create({
    rev: 1,
    hash: 'h',
    autosaveUrl: '/autosave',
    fetch: function() { return Promise.resolve(forbiddenResponse()); },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var result = await session.settleAndSubmit(form, '/admin/articles/1/publish');

  assert.equal(result.allowed, false);
  assert.equal(submitted, false);
  assert.equal(revInput.value, '');
});

test('onComeAlive: fires once, only after a successful save that follows a change', async function() {
  var fired = 0;
  var rev = 1;
  var session = EditorSession.create({
    rev: rev,
    hash: 'h',
    autosaveUrl: '/autosave',
    fetch: function() {
      rev++;
      return Promise.resolve(okResponse(rev, 'h' + rev));
    },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; },
    onComeAlive: function() { fired++; }
  });

  var nothingPendingResult = await session.settle('/admin/articles/1/publish');
  assert.equal(nothingPendingResult.allowed, true);
  assert.equal(fired, 0);

  session.noteChange();
  await session.settle('/admin/articles/1/publish');
  assert.equal(fired, 1);

  session.noteChange();
  await session.settle('/admin/articles/1/publish');
  assert.equal(fired, 1);
});

test('create response switches the autosave endpoint to the created Article\'s, for the next save and the pagehide flush', async function() {
  var urls = [];
  var rev = 0;
  var session = EditorSession.create({
    rev: 0,
    hash: '',
    autosaveUrl: '/admin/articles/autosave',
    autosaveUrlForId: function(id) { return '/admin/articles/' + id + '/autosave'; },
    fetch: function(url) {
      urls.push(url);
      if (urls.length === 1) {
        return Promise.resolve({ ok: true, status: 200, json: function() {
          return Promise.resolve({ id: 42, rev: 1, hash: 'h1' });
        } });
      }
      rev++;
      return Promise.resolve(okResponse(1 + rev, 'h' + (1 + rev)));
    },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var first = await session.settle('/admin/articles/publish');
  assert.equal(urls[0], '/admin/articles/autosave');
  assert.equal(first.rev, 1);
  assert.equal(session.getState().articleId, 42);
  assert.equal(session.getState().autosaveUrl, '/admin/articles/42/autosave');

  session.noteChange();
  var second = await session.settle('/admin/articles/42/publish');
  assert.equal(urls[1], '/admin/articles/42/autosave');
  assert.equal(second.rev, 2);

  session.noteChange();
  session.flushOnUnload();
  assert.equal(urls[2], '/admin/articles/42/autosave');
});

test('create response adopts the id: address bar switches, marked forms get their actions, and their buttons are enabled', async function() {
  var historyCalls = [];
  var publishBtn = { disabled: true };
  var publishForm = { action: '', querySelector: function() { return publishBtn; } };
  var imageBtn = { disabled: true };
  var imageForm = { action: '', querySelector: function() { return imageBtn; } };

  var session = EditorSession.create({
    rev: 0,
    hash: '',
    autosaveUrl: '/admin/articles/autosave',
    autosaveUrlForId: function(id) { return '/admin/articles/' + id + '/autosave'; },
    history: { replaceState: function(state, title, url) { historyCalls.push(url); } },
    editUrlForId: function(id) { return '/admin/articles/' + id + '/edit'; },
    actionUrlForId: function(id, suffix) { return '/admin/articles/' + id + '/' + suffix; },
    markedForms: [
      { suffix: 'publish', form: publishForm },
      { suffix: 'image', form: imageForm }
    ],
    fetch: function() {
      return Promise.resolve({ ok: true, status: 200, json: function() {
        return Promise.resolve({ id: 7, rev: 1, hash: 'h1' });
      } });
    },
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: {}, raw: '{}' }; },
    getCSRFToken: function() { return ''; }
  });

  session.noteChange();
  var result = await session.settle('/admin/articles/publish');

  assert.equal(result.allowed, true);
  assert.deepEqual(historyCalls, ['/admin/articles/7/edit']);
  assert.equal(publishForm.action, '/admin/articles/7/publish');
  assert.equal(publishBtn.disabled, false);
  assert.equal(imageForm.action, '/admin/articles/7/image');
  assert.equal(imageBtn.disabled, false);
});

test('autosave calls the injected fetch without opts as the receiver', async function() {
  // Browsers throw TypeError: Illegal invocation when window.fetch is called
  // as a method on some other object (e.g. opts.fetch(...)); this stub
  // mimics that receiver check so a regression here fails the same way a
  // real browser would.
  function fetchStub(url, init) {
    if (this !== undefined && this !== globalThis) {
      throw new TypeError('Illegal invocation');
    }
    return Promise.resolve(okResponse(6, 'h1'));
  }

  var session = EditorSession.create({
    rev: 5,
    hash: 'h0',
    autosaveUrl: '/autosave',
    fetch: fetchStub,
    sha256: function() { return Promise.resolve(''); },
    getDocument: function() { return { doc: { a: 1 }, raw: '{"a":1}' }; },
    getCSRFToken: function() { return 'csrf'; }
  });

  session.noteChange();
  var result = await session.settle('/admin/articles/1/publish');

  assert.equal(result.allowed, true);
  assert.equal(result.rev, 6);
});

test('classifyAction: an action ending in /discard is abandon, everything else is flush', function() {
  assert.equal(EditorSession.classifyAction('/admin/articles/9/discard'), 'abandon');
  assert.equal(EditorSession.classifyAction('/admin/petition/discard'), 'abandon');
  assert.equal(EditorSession.classifyAction('/admin/articles/9/publish'), 'flush');
  assert.equal(EditorSession.classifyAction('/admin/articles/9/image'), 'flush');
  assert.equal(EditorSession.classifyAction('/admin/petition/goal'), 'flush');
  assert.equal(EditorSession.classifyAction('/admin/petition/open'), 'flush');
  assert.equal(EditorSession.classifyAction(''), 'flush');
});
