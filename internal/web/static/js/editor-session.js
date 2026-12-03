(function() {
  'use strict';

  var DEFAULT_IDLE_DELAY = 2000;
  var DEFAULT_CEILING_DELAY = 15000;

  function classifyAction(action) {
    return /\/discard$/.test(action || '') ? 'abandon' : 'flush';
  }

  function formatTime(now) {
    var d = now || new Date();
    return (d.getHours() < 10 ? '0' : '') + d.getHours() + ':' + (d.getMinutes() < 10 ? '0' : '') + d.getMinutes();
  }

  function create(opts) {
    opts = opts || {};

    var state = {
      rev: opts.rev || 0,
      lastHash: opts.hash || '',
      articleId: opts.articleId || null,
      autosaveUrl: opts.autosaveUrl,
      frozen: !!opts.frozen,
      hasChanges: false,
      changeVersion: 0,
      inFlight: null,
      abandoned: false,
      cameAlive: false
    };

    var timers = { saveTimer: null, ceilingTimer: null };
    var idleDelay = opts.idleDelay || DEFAULT_IDLE_DELAY;
    var ceilingDelay = opts.ceilingDelay || DEFAULT_CEILING_DELAY;

    function status(type, msg) {
      if (opts.onStatus) opts.onStatus(type, msg);
    }

    // adoptId runs once, on the first autosave response that carries a new
    // Article id: it switches the address bar to the Article's edit URL,
    // and gives each marked form (Publish, hero image) its action for that
    // id and enables its button, so the new-Article page's inert forms come
    // alive without a reload.
    function adoptId(id) {
      if (opts.history && opts.editUrlForId) {
        opts.history.replaceState({}, '', opts.editUrlForId(id));
      }
      if (opts.markedForms) {
        opts.markedForms.forEach(function(mf) {
          if (opts.actionUrlForId) mf.form.action = opts.actionUrlForId(id, mf.suffix);
          var btn = mf.form.querySelector('button[type="submit"]');
          if (btn) btn.disabled = false;
        });
      }
    }

    function performSave() {
      var docInfo = opts.getDocument();
      var bodyObj = { document: docInfo.doc, rev: state.rev };
      var csrf = opts.getCSRFToken ? opts.getCSRFToken() : '';
      var doFetch = opts.fetch;

      return doFetch(state.autosaveUrl, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
        body: JSON.stringify(bodyObj)
      }).then(function(resp) {
        if (resp.ok) {
          return resp.json().then(function(data) {
            if (data.id) {
              state.articleId = data.id;
              if (opts.autosaveUrlForId) state.autosaveUrl = opts.autosaveUrlForId(data.id);
              adoptId(data.id);
              if (opts.onCreated) opts.onCreated(data.id);
            }
            state.rev = data.rev;
            state.lastHash = data.hash;
            return 'saved';
          });
        }
        if (resp.status === 409) {
          return resp.json().then(function(conflict) {
            return opts.sha256(docInfo.raw).then(function(clientHash) {
              if (conflict.hash === clientHash) {
                state.rev = conflict.rev;
                state.lastHash = conflict.hash;
                return 'saved';
              }
              state.frozen = true;
              return 'conflict';
            });
          });
        }
        if (resp.status === 403) {
          state.frozen = true;
          return 'forbidden';
        }
        return 'error';
      }).catch(function() {
        return 'error';
      });
    }

    function autosave() {
      if (state.frozen) return Promise.resolve('frozen');
      if (state.inFlight) return state.inFlight;

      clearTimeout(timers.saveTimer);
      timers.saveTimer = null;

      var hadChanges = state.hasChanges;
      var dispatchVersion = state.changeVersion;
      status('saving', 'Saving…');

      var p = performSave().then(function(outcome) {
        state.inFlight = null;
        if (outcome === 'saved') {
          // A change noted after this save was dispatched was never part of
          // the request, so it must stay pending even though this one landed.
          state.hasChanges = state.changeVersion !== dispatchVersion;
          clearTimeout(timers.ceilingTimer);
          timers.ceilingTimer = null;
          status('saved', 'Saved ' + formatTime());
          if (hadChanges && !state.cameAlive) {
            state.cameAlive = true;
            if (opts.onComeAlive) opts.onComeAlive();
          }
        } else if (outcome === 'conflict') {
          clearTimeout(timers.saveTimer);
          timers.saveTimer = null;
          clearTimeout(timers.ceilingTimer);
          timers.ceilingTimer = null;
          status('error', 'Save conflict. Someone else saved a different version. Reload to see their changes (yours will be lost).');
        } else if (outcome === 'forbidden') {
          status('error', 'Session expired. Please reload the page.');
        } else {
          status('error', 'Save failed. Check your connection and try again.');
        }
        return outcome;
      });

      state.inFlight = p;
      return p;
    }

    function unref(timer) {
      if (timer && typeof timer.unref === 'function') timer.unref();
      return timer;
    }

    function noteChange() {
      if (state.frozen) return;
      state.hasChanges = true;
      state.changeVersion++;
      clearTimeout(timers.saveTimer);
      timers.saveTimer = unref(setTimeout(autosave, idleDelay));
      if (!timers.ceilingTimer) {
        timers.ceilingTimer = unref(setTimeout(function() {
          if (!state.inFlight) autosave();
        }, ceilingDelay));
      }
    }

    function cancelTimers() {
      clearTimeout(timers.saveTimer);
      timers.saveTimer = null;
      clearTimeout(timers.ceilingTimer);
      timers.ceilingTimer = null;
    }

    function flush() {
      if (state.frozen) return Promise.resolve({ allowed: false });

      var pending = state.inFlight;
      if (!pending && state.hasChanges) {
        pending = autosave();
      }
      if (!pending) return Promise.resolve({ allowed: true, rev: state.rev });

      return pending.then(function() {
        if (state.frozen) return { allowed: false };
        if (!state.hasChanges) return { allowed: true, rev: state.rev };
        // A change landed while the awaited save was in flight: that save's
        // request never saw it, so one more save is needed before leaving.
        return autosave().then(function() {
          return state.frozen ? { allowed: false } : { allowed: true, rev: state.rev };
        });
      });
    }

    function settle(action) {
      if (classifyAction(action) === 'abandon') {
        cancelTimers();
        state.hasChanges = false;
        state.abandoned = true;
        return Promise.resolve({ allowed: true, rev: state.rev });
      }
      return flush();
    }

    // settleAndSubmit settles the Working Copy for a form's action (T3),
    // then — if allowed — writes the settled rev into the form's rev input
    // and submits it. The form never carries the document itself: Publish
    // and Discard validate and act on the Working Copy already saved by
    // autosave, not on anything resubmitted here (ADR-0043).
    function settleAndSubmit(form, action) {
      return settle(action).then(function(result) {
        if (!result.allowed) return result;
        var revInput = form.querySelector('input[name="rev"]');
        if (revInput) revInput.value = result.rev;
        form.submit();
        return result;
      });
    }

    function flushOnUnload() {
      if (state.abandoned || state.frozen || !state.hasChanges) return;
      var docInfo = opts.getDocument();
      var bodyObj = { document: docInfo.doc, rev: state.rev };
      var csrf = opts.getCSRFToken ? opts.getCSRFToken() : '';
      var doFetch = opts.fetch;
      doFetch(state.autosaveUrl, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
        body: JSON.stringify(bodyObj),
        keepalive: true
      });
    }

    function getState() {
      return {
        rev: state.rev,
        lastHash: state.lastHash,
        articleId: state.articleId,
        autosaveUrl: state.autosaveUrl,
        frozen: state.frozen,
        hasChanges: state.hasChanges,
        abandoned: state.abandoned,
        cameAlive: state.cameAlive
      };
    }

    return {
      noteChange: noteChange,
      settle: settle,
      settleAndSubmit: settleAndSubmit,
      flushOnUnload: flushOnUnload,
      getState: getState
    };
  }

  var EditorSession = {
    create: create,
    classifyAction: classifyAction
  };

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = EditorSession;
  }
  if (typeof globalThis !== 'undefined') {
    globalThis.EditorSession = EditorSession;
  }
})();
