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
  if (stepperControllers.length > 0) {
    document.addEventListener('keydown', function (e) {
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
})();
