(function () {
  'use strict';

  // 1. 主题切换（支持 URL ?theme=、手动切换、以及来自 Askify 宿主的 postMessage 同步）
  var VALID_THEMES = { sepia: true, sheet: true, darkroom: true };

  function applyTheme(theme) {
    if (!VALID_THEMES[theme]) return;
    document.documentElement.setAttribute('data-theme', theme);
    document.querySelectorAll('[data-theme-pick]').forEach(function (btn) {
      btn.classList.toggle('active', btn.getAttribute('data-theme-pick') === theme);
    });
  }

  var params = new URLSearchParams(window.location.search);
  var queryTheme = params.get('theme');
  if (queryTheme && VALID_THEMES[queryTheme]) {
    applyTheme(queryTheme);
  } else {
    applyTheme(document.documentElement.getAttribute('data-theme') || 'sepia');
  }

  document.addEventListener('click', function (e) {
    var themeBtn = e.target.closest('[data-theme-pick]');
    if (themeBtn) {
      applyTheme(themeBtn.getAttribute('data-theme-pick'));
    }
  });

  window.addEventListener('message', function (e) {
    if (e.data && e.data.type === 'askify:theme' && VALID_THEMES[e.data.theme]) {
      applyTheme(e.data.theme);
    }
  });

  // 2. 双向图文联动高亮：在容器 [data-link-scope] 内联动 [data-highlight] 与 SVG [data-node]/[data-edge]
  document.querySelectorAll('[data-link-scope]').forEach(function (scope) {
    var pinned = null;

    function setHighlight(key) {
      var svgs = scope.querySelectorAll('svg');
      svgs.forEach(function (svg) {
        svg.classList.toggle('has-highlight', Boolean(key));
      });
      var keys = key ? key.split(',').map(function (s) { return s.trim(); }) : [];
      scope.querySelectorAll('[data-node],[data-edge],[data-highlight]').forEach(function (el) {
        var raw = el.getAttribute('data-node') || el.getAttribute('data-edge') || el.getAttribute('data-highlight') || '';
        var tokens = raw.split(',').map(function (s) { return s.trim(); });
        var hit = keys.length > 0 && tokens.some(function (t) { return keys.indexOf(t) !== -1; });
        el.classList.toggle('is-lit', hit);
      });
    }

    scope.addEventListener('mouseover', function (e) {
      if (pinned) return;
      var target = e.target.closest('[data-highlight],[data-node]');
      if (!target || !scope.contains(target)) return;
      var key = target.getAttribute('data-highlight') || target.getAttribute('data-node');
      setHighlight(key);
    });

    scope.addEventListener('mouseout', function (e) {
      if (pinned) return;
      var target = e.target.closest('[data-highlight],[data-node]');
      if (!target || !scope.contains(target)) return;
      setHighlight(null);
    });

    scope.addEventListener('click', function (e) {
      var target = e.target.closest('[data-highlight],[data-node]');
      if (!target || !scope.contains(target)) {
        if (pinned) {
          pinned = null;
          setHighlight(null);
        }
        return;
      }
      var key = target.getAttribute('data-highlight') || target.getAttribute('data-node');
      pinned = pinned === key ? null : key;
      setHighlight(pinned);
    });
  });

  // 3. 单步推演器 Stepper（[data-stepper] 内支持按钮、步骤条、全局键盘 ←/→ 与联动高亮 SVG）
  var stepperControllers = [];

  document.querySelectorAll('[data-stepper]').forEach(function (stepper) {
    var pills = Array.prototype.slice.call(stepper.querySelectorAll('[data-step-btn]'));
    var panels = Array.prototype.slice.call(stepper.querySelectorAll('[data-step-panel]'));
    var prevBtn = stepper.querySelector('[data-step-prev]');
    var nextBtn = stepper.querySelector('[data-step-next]');
    var counter = stepper.querySelector('[data-step-counter]');
    var svg = stepper.querySelector('svg');
    var current = 0;

    function renderStep(idx) {
      if (idx < 0 || idx >= panels.length) return false;
      current = idx;
      pills.forEach(function (p, i) { p.classList.toggle('active', i === current); });
      panels.forEach(function (p, i) { p.classList.toggle('active', i === current); });
      if (prevBtn) prevBtn.disabled = current === 0;
      if (nextBtn) nextBtn.disabled = current === panels.length - 1;
      if (counter) counter.textContent = (current + 1) + ' / ' + panels.length;

      if (svg) {
        var litAttr = panels[current].getAttribute('data-lit') || '';
        var litKeys = litAttr ? litAttr.split(',').map(function (s) { return s.trim(); }) : [];
        svg.classList.toggle('has-highlight', litKeys.length > 0);
        svg.querySelectorAll('[data-node],[data-edge]').forEach(function (el) {
          var raw = el.getAttribute('data-node') || el.getAttribute('data-edge') || '';
          var tokens = raw.split(',').map(function (s) { return s.trim(); });
          var hit = litKeys.some(function (k) { return tokens.indexOf(k) !== -1; });
          el.classList.toggle('is-lit', hit);
        });
      }
      return true;
    }

    pills.forEach(function (p, i) {
      p.addEventListener('click', function () { renderStep(i); });
    });
    if (prevBtn) prevBtn.addEventListener('click', function () { renderStep(current - 1); });
    if (nextBtn) nextBtn.addEventListener('click', function () { renderStep(current + 1); });

    if (panels.length > 0) {
      renderStep(0);
      stepperControllers.push({
        el: stepper,
        stepBy: function (delta) { return renderStep(current + delta); },
      });
    }
  });

  // 全局键盘 ← / → 翻页：优先作用于焦点所在 stepper，其次作用于当前视口最居中的可见 stepper
  var codeDrawerOpen = false;
  if (stepperControllers.length > 0) {
    document.addEventListener('keydown', function (e) {
      if (codeDrawerOpen) return;
      if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
      if (e.altKey || e.ctrlKey || e.metaKey) return;
      var target = e.target;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable)) {
        return;
      }

      var focusedEl = target && target.closest ? target.closest('[data-stepper]') : null;
      var chosen = null;
      if (focusedEl) {
        for (var i = 0; i < stepperControllers.length; i++) {
          if (stepperControllers[i].el === focusedEl) {
            chosen = stepperControllers[i];
            break;
          }
        }
      }

      if (!chosen) {
        var visible = stepperControllers.filter(function (c) { return c.el.offsetParent !== null; });
        if (visible.length === 1) {
          chosen = visible[0];
        } else if (visible.length > 1) {
          var vpMid = window.innerHeight / 2;
          var bestDist = Infinity;
          visible.forEach(function (c) {
            var rect = c.el.getBoundingClientRect();
            if (rect.bottom < 0 || rect.top > window.innerHeight) return;
            var dist = Math.abs((rect.top + rect.bottom) / 2 - vpMid);
            if (dist < bestDist) {
              bestDist = dist;
              chosen = c;
            }
          });
          if (!chosen) chosen = visible[0];
        }
      }

      if (chosen) {
        var delta = e.key === 'ArrowRight' ? 1 : -1;
        if (chosen.stepBy(delta)) {
          e.preventDefault();
        }
      }
    });
  }

  // 4. 轻量选项卡 Tabs（[data-tabs]）
  document.querySelectorAll('[data-tabs]').forEach(function (group) {
    var btns = Array.prototype.slice.call(group.querySelectorAll('[data-tab-btn]'));
    var panes = Array.prototype.slice.call(group.querySelectorAll('[data-tab-pane]'));

    function selectTab(id) {
      btns.forEach(function (b) { b.classList.toggle('active', b.getAttribute('data-tab-btn') === id); });
      panes.forEach(function (p) { p.classList.toggle('active', p.getAttribute('data-tab-pane') === id); });
    }

    btns.forEach(function (b) {
      b.addEventListener('click', function () { selectTab(b.getAttribute('data-tab-btn')); });
    });
    if (btns.length > 0) selectTab(btns[0].getAttribute('data-tab-btn'));
  });

  // 5. 离线源码查看抽屉（消费由 build_explainer.py 预内联的 #ex-source-bundle）
  var sourceBundleEl = document.getElementById('ex-source-bundle');
  if (sourceBundleEl) {
    var sourceEntries = [];
    try {
      sourceEntries = JSON.parse(sourceBundleEl.textContent || '[]');
    } catch (_err) {
      sourceEntries = [];
    }

    var sourceIndexById = {};
    sourceEntries.forEach(function (entry, idx) {
      if (entry && entry.id) sourceIndexById[entry.id] = idx;
    });

    if (sourceEntries.length > 0) {
      var backdrop = null;
      var drawer = null;
      var pathEl = null;
      var subEl = null;
      var bodyEl = null;
      var copyBtn = null;
      var prevSourceBtn = null;
      var nextSourceBtn = null;
      var counterEl = null;
      var activeSourceIdx = 0;

      function ensureDrawer() {
        if (drawer) return;
        backdrop = document.createElement('div');
        backdrop.className = 'ex-code-backdrop';
        backdrop.addEventListener('click', closeDrawer);

        drawer = document.createElement('aside');
        drawer.className = 'ex-code-drawer';
        drawer.setAttribute('role', 'dialog');
        drawer.setAttribute('aria-modal', 'true');
        drawer.setAttribute('aria-label', '源码查看器');

        drawer.innerHTML =
          '<div class="ex-code-drawer-head">' +
            '<div class="ex-code-drawer-meta">' +
              '<div class="ex-code-drawer-path"></div>' +
              '<div class="ex-code-drawer-sub"></div>' +
            '</div>' +
            '<div class="ex-code-drawer-actions">' +
              '<button type="button" class="ex-btn" data-code-copy>复制代码</button>' +
              '<button type="button" class="ex-btn" data-code-close>关闭</button>' +
            '</div>' +
          '</div>' +
          '<div class="ex-code-drawer-body"></div>' +
          '<div class="ex-code-drawer-foot">' +
            '<span class="mono" data-code-counter></span>' +
            '<div style="display:flex;align-items:center;gap:6px;">' +
              '<button type="button" class="ex-btn" data-code-prev>上一处</button>' +
              '<button type="button" class="ex-btn" data-code-next>下一处</button>' +
            '</div>' +
          '</div>';

        document.body.appendChild(backdrop);
        document.body.appendChild(drawer);

        pathEl = drawer.querySelector('.ex-code-drawer-path');
        subEl = drawer.querySelector('.ex-code-drawer-sub');
        bodyEl = drawer.querySelector('.ex-code-drawer-body');
        copyBtn = drawer.querySelector('[data-code-copy]');
        prevSourceBtn = drawer.querySelector('[data-code-prev]');
        nextSourceBtn = drawer.querySelector('[data-code-next]');
        counterEl = drawer.querySelector('[data-code-counter]');

        drawer.querySelector('[data-code-close]').addEventListener('click', closeDrawer);
        copyBtn.addEventListener('click', copyCurrentSource);
        prevSourceBtn.addEventListener('click', function () {
          if (activeSourceIdx > 0) openSourceByIndex(activeSourceIdx - 1);
        });
        nextSourceBtn.addEventListener('click', function () {
          if (activeSourceIdx < sourceEntries.length - 1) openSourceByIndex(activeSourceIdx + 1);
        });
      }

      function formatPlainSource(entry) {
        return (entry.hunks || []).map(function (hunk) {
          return (hunk.lines || []).join('\n');
        }).join('\n\n// ...\n\n');
      }

      function copyCurrentSource() {
        var entry = sourceEntries[activeSourceIdx];
        if (!entry) return;
        var text = formatPlainSource(entry);
        function markCopied() {
          copyBtn.textContent = '已复制';
          window.setTimeout(function () { copyBtn.textContent = '复制代码'; }, 1400);
        }
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(markCopied, fallbackCopy);
        } else {
          fallbackCopy();
        }
        function fallbackCopy() {
          var ta = document.createElement('textarea');
          ta.value = text;
          ta.style.position = 'fixed';
          ta.style.opacity = '0';
          document.body.appendChild(ta);
          ta.select();
          try { document.execCommand('copy'); markCopied(); } catch (_e) {}
          document.body.removeChild(ta);
        }
      }

      function renderSourceEntry(entry) {
        pathEl.textContent = entry.path || entry.label || '';
        subEl.innerHTML = '';
        var langChip = document.createElement('span');
        langChip.className = 'ex-chip accent';
        langChip.textContent = entry.language || 'text';
        subEl.appendChild(langChip);

        var infoText = document.createElement('span');
        var rangeSummary = (entry.hunks || []).map(function (h) {
          return h.focusStart === h.focusEnd ? ('L' + h.focusStart) : ('L' + h.focusStart + '-' + h.focusEnd);
        }).join(', ');
        infoText.textContent = (rangeSummary ? ('定位 ' + rangeSummary + ' · ') : '') + '全文件 ' + (entry.totalLines || 0) + ' 行';
        subEl.appendChild(infoText);

        bodyEl.innerHTML = '';
        var prevEndLine = null;
        (entry.hunks || []).forEach(function (hunk, hunkIdx) {
          if (hunkIdx > 0 && prevEndLine !== null && hunk.startLine > prevEndLine + 1) {
            var gap = document.createElement('div');
            gap.className = 'ex-code-hunk-gap';
            gap.textContent = '··· 省略 ' + (hunk.startLine - prevEndLine - 1) + ' 行 ···';
            bodyEl.appendChild(gap);
          }

          var card = document.createElement('div');
          card.className = 'ex-code-hunk';
          var table = document.createElement('table');
          table.className = 'ex-code-table';
          var tbody = document.createElement('tbody');

          (hunk.lines || []).forEach(function (lineText, offset) {
            var lineNo = hunk.startLine + offset;
            var tr = document.createElement('tr');
            tr.className = 'ex-code-row';
            if (lineNo >= hunk.focusStart && lineNo <= hunk.focusEnd) {
              tr.classList.add('is-focus');
            }
            var tdLn = document.createElement('td');
            tdLn.className = 'ex-code-ln';
            tdLn.textContent = String(lineNo);
            var tdTx = document.createElement('td');
            tdTx.className = 'ex-code-tx';
            tdTx.textContent = lineText;
            tr.appendChild(tdLn);
            tr.appendChild(tdTx);
            tbody.appendChild(tr);
          });

          table.appendChild(tbody);
          card.appendChild(table);
          if (hunk.truncated) {
            var note = document.createElement('div');
            note.className = 'ex-code-truncated';
            note.textContent = '单片段已达内联行数上限，以上展示前段核心代码。';
            card.appendChild(note);
          }
          bodyEl.appendChild(card);
          prevEndLine = hunk.endLine;
        });

        bodyEl.scrollTop = 0;
        var firstFocus = bodyEl.querySelector('.ex-code-row.is-focus');
        if (firstFocus && firstFocus.scrollIntoView) {
          firstFocus.scrollIntoView({ block: 'center' });
        }

        counterEl.textContent = '源码引用 ' + (activeSourceIdx + 1) + ' / ' + sourceEntries.length + ' · Esc 关闭';
        prevSourceBtn.disabled = activeSourceIdx <= 0;
        nextSourceBtn.disabled = activeSourceIdx >= sourceEntries.length - 1;
        prevSourceBtn.style.display = sourceEntries.length > 1 ? '' : 'none';
        nextSourceBtn.style.display = sourceEntries.length > 1 ? '' : 'none';
      }

      function openSourceByIndex(idx) {
        if (idx < 0 || idx >= sourceEntries.length) return;
        ensureDrawer();
        activeSourceIdx = idx;
        renderSourceEntry(sourceEntries[idx]);
        backdrop.classList.add('open');
        drawer.classList.add('open');
        codeDrawerOpen = true;
      }

      function closeDrawer() {
        if (!drawer) return;
        backdrop.classList.remove('open');
        drawer.classList.remove('open');
        codeDrawerOpen = false;
      }

      document.addEventListener('click', function (e) {
        var trigger = e.target.closest('[data-code-id]');
        if (!trigger) return;
        var id = trigger.getAttribute('data-code-id');
        if (id in sourceIndexById) {
          e.preventDefault();
          e.stopPropagation();
          openSourceByIndex(sourceIndexById[id]);
        }
      });

      document.addEventListener('keydown', function (e) {
        if (codeDrawerOpen) {
          if (e.key === 'Escape') {
            e.preventDefault();
            closeDrawer();
          } else if (e.key === 'ArrowLeft' && activeSourceIdx > 0) {
            e.preventDefault();
            openSourceByIndex(activeSourceIdx - 1);
          } else if (e.key === 'ArrowRight' && activeSourceIdx < sourceEntries.length - 1) {
            e.preventDefault();
            openSourceByIndex(activeSourceIdx + 1);
          }
          return;
        }
        if (e.key === 'Enter' || e.key === ' ') {
          var trigger = e.target && e.target.closest ? e.target.closest('[data-code-id]') : null;
          if (trigger) {
            var id = trigger.getAttribute('data-code-id');
            if (id in sourceIndexById) {
              e.preventDefault();
              e.stopPropagation();
              openSourceByIndex(sourceIndexById[id]);
            }
          }
        }
      });
    }
  }
})();
