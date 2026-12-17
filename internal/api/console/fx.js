// Cyber-Aurora Luxe progressive enhancement: ambient starfield/aurora canvas,
// pointer spotlight tracking (--mx / --my), and tactile button ripples.
(function () {
  "use strict";
  if (typeof window === "undefined" || typeof document === "undefined") return;

  var reducedMotion = false;
  try {
    reducedMotion = Boolean(
      window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches
    );
  } catch (_) {}

  var SPOTLIGHT_SELECTOR = [
    ".kpi-card",
    ".acc-hud-card",
    ".acc-blade",
    ".ben-hud-card",
    ".ben-claim-card",
    ".ben-offer-card",
    ".key-hud-card",
    ".key-card",
    ".log-hud-card",
    ".arm-hud-card",
    ".arm-preset-card",
    ".set-hud-card",
    ".set-card",
    ".set-strategy-card",
    ".trend-panel",
    ".matrix-panel",
    ".panel",
    ".gate"
  ].join(",");

  var RIPPLE_SELECTOR = ".btn.primary, .nav a";

  var pointer = { x: -9999, y: -9999, active: false };

  // ---- 1. Pointer spotlight (--mx, --my) ----
  var pendingCard = null;
  var pendingX = 0;
  var pendingY = 0;
  var spotRaf = 0;

  function flushSpotlight() {
    spotRaf = 0;
    if (!pendingCard) return;
    var rect = pendingCard.getBoundingClientRect();
    pendingCard.style.setProperty("--mx", (pendingX - rect.left).toFixed(1) + "px");
    pendingCard.style.setProperty("--my", (pendingY - rect.top).toFixed(1) + "px");
    pendingCard = null;
  }

  document.addEventListener(
    "pointermove",
    function (e) {
      pointer.x = e.clientX;
      pointer.y = e.clientY;
      pointer.active = true;
      if (reducedMotion || !e.target || !e.target.closest) return;
      var card = e.target.closest(SPOTLIGHT_SELECTOR);
      if (!card) return;
      pendingCard = card;
      pendingX = e.clientX;
      pendingY = e.clientY;
      if (!spotRaf && window.requestAnimationFrame) {
        spotRaf = window.requestAnimationFrame(flushSpotlight);
      }
    },
    { passive: true }
  );

  document.addEventListener(
    "pointerleave",
    function () {
      pointer.active = false;
    },
    { passive: true }
  );

  // ---- 2. Tactile ripple on primary buttons and nav links ----
  document.addEventListener(
    "pointerdown",
    function (e) {
      if (reducedMotion || !e.target || !e.target.closest) return;
      var target = e.target.closest(RIPPLE_SELECTOR);
      if (!target || target.disabled) return;
      var rect = target.getBoundingClientRect();
      if (!rect.width || !rect.height) return;
      var span = document.createElement("span");
      span.className = "luxe-ripple";
      span.style.left = (e.clientX - rect.left) + "px";
      span.style.top = (e.clientY - rect.top) + "px";
      target.appendChild(span);
      var cleaned = false;
      function cleanup() {
        if (cleaned) return;
        cleaned = true;
        if (span.parentNode) span.parentNode.removeChild(span);
      }
      span.addEventListener("animationend", cleanup, { once: true });
      window.setTimeout(cleanup, 650);
    },
    { passive: true }
  );

  // ---- 3. Ambient Aurora & Constellation Canvas ----
  if (reducedMotion) return;

  function initAmbientCanvas() {
    if (!document.body || document.querySelector(".luxe-ambient-canvas")) return;
    var canvas = document.createElement("canvas");
    canvas.className = "luxe-ambient-canvas";
    canvas.setAttribute("aria-hidden", "true");
    document.body.insertBefore(canvas, document.body.firstChild);

    var ctx = canvas.getContext && canvas.getContext("2d");
    if (!ctx) return;

    var width = 0;
    var height = 0;
    var dpr = 1;
    var particles = [];
    var orbs = [];
    var rafId = 0;
    var lastTime = 0;

    var DARK_COLORS = [
      "56, 189, 248",
      "59, 130, 246",
      "168, 85, 247",
      "34, 211, 238",
      "244, 63, 94"
    ];
    var LIGHT_COLORS = [
      "37, 99, 235",
      "8, 145, 178",
      "124, 58, 237",
      "14, 165, 233",
      "219, 39, 119"
    ];

    function seedParticles() {
      var area = Math.max(width * height, 320000);
      var count = Math.max(24, Math.min(68, Math.round(area / 28000)));
      particles = [];
      for (var i = 0; i < count; i++) {
        particles.push({
          x: Math.random() * width,
          y: Math.random() * height,
          vx: (Math.random() - 0.5) * 0.24,
          vy: (Math.random() - 0.5) * 0.22 - 0.04,
          r: 1.0 + Math.random() * 1.9,
          alpha: 0.25 + Math.random() * 0.55,
          phase: Math.random() * Math.PI * 2,
          colorIdx: i % DARK_COLORS.length
        });
      }
      orbs = [
        { rx: 0.22, ry: 0.18, radius: 260, speed: 0.00028, phase: 0.2, colorIdx: 1 },
        { rx: 0.78, ry: 0.24, radius: 240, speed: 0.00024, phase: 2.1, colorIdx: 0 },
        { rx: 0.55, ry: 0.76, radius: 280, speed: 0.00021, phase: 4.0, colorIdx: 2 }
      ];
    }

    function resize() {
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      width = window.innerWidth || document.documentElement.clientWidth || 1280;
      height = window.innerHeight || document.documentElement.clientHeight || 800;
      canvas.width = Math.round(width * dpr);
      canvas.height = Math.round(height * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      if (!particles.length) {
        seedParticles();
      } else {
        for (var i = 0; i < particles.length; i++) {
          if (particles[i].x > width) particles[i].x = Math.random() * width;
          if (particles[i].y > height) particles[i].y = Math.random() * height;
        }
      }
    }

    function frame(now) {
      rafId = 0;
      if (document.hidden) return;
      var dt = lastTime ? Math.min(48, now - lastTime) : 16;
      lastTime = now;
      var step = dt / 16.67;

      var isLight = document.documentElement && document.documentElement.dataset.theme === "light";
      var palette = isLight ? LIGHT_COLORS : DARK_COLORS;
      var onGate = Boolean(document.querySelector(".gate-wrap"));
      var intensity = onGate ? 1.0 : 0.55;

      ctx.clearRect(0, 0, width, height);

      // Soft drifting aurora nebula bokeh
      for (var o = 0; o < orbs.length; o++) {
        var orb = orbs[o];
        var ox = width * (orb.rx + Math.sin(now * orb.speed + orb.phase) * 0.06);
        var oy = height * (orb.ry + Math.cos(now * orb.speed * 1.15 + orb.phase) * 0.05);
        var grad = ctx.createRadialGradient(ox, oy, 0, ox, oy, orb.radius);
        var rgb = palette[orb.colorIdx];
        var peak = (isLight ? 0.065 : 0.095) * intensity;
        grad.addColorStop(0, "rgba(" + rgb + "," + peak.toFixed(3) + ")");
        grad.addColorStop(1, "rgba(" + rgb + ",0)");
        ctx.fillStyle = grad;
        ctx.beginPath();
        ctx.arc(ox, oy, orb.radius, 0, Math.PI * 2);
        ctx.fill();
      }

      // Starfield motes + subtle pointer drift
      var linkDist = onGate ? 132 : 96;
      var linkDistSq = linkDist * linkDist;

      for (var i = 0; i < particles.length; i++) {
        var p = particles[i];
        p.x += p.vx * step;
        p.y += p.vy * step;
        if (pointer.active && onGate) {
          var pdx = pointer.x - p.x;
          var pdy = pointer.y - p.y;
          var pd2 = pdx * pdx + pdy * pdy;
          if (pd2 > 16 && pd2 < 36000) {
            p.x += (pdx / Math.sqrt(pd2)) * 0.18 * step;
            p.y += (pdy / Math.sqrt(pd2)) * 0.18 * step;
          }
        }
        if (p.x < -12) p.x = width + 12;
        if (p.x > width + 12) p.x = -12;
        if (p.y < -12) p.y = height + 12;
        if (p.y > height + 12) p.y = -12;

        var twinkle = 0.65 + 0.35 * Math.sin(now * 0.002 + p.phase);
        var a = p.alpha * twinkle * (isLight ? 0.65 : 0.9) * intensity;
        ctx.fillStyle = "rgba(" + palette[p.colorIdx] + "," + a.toFixed(3) + ")";
        ctx.beginPath();
        ctx.arc(p.x, p.y, p.r, 0, Math.PI * 2);
        ctx.fill();
      }

      // Constellation links (stronger on login gate, subtle in console)
      ctx.lineWidth = 0.85;
      for (var i = 0; i < particles.length; i++) {
        var a1 = particles[i];
        for (var j = i + 1; j < particles.length; j++) {
          var a2 = particles[j];
          var dx = a1.x - a2.x;
          var dy = a1.y - a2.y;
          var d2 = dx * dx + dy * dy;
          if (d2 < linkDistSq) {
            var lineAlpha = (1 - d2 / linkDistSq) * (onGate ? 0.18 : 0.075) * (isLight ? 0.85 : 1);
            ctx.strokeStyle = "rgba(" + palette[a1.colorIdx] + "," + lineAlpha.toFixed(3) + ")";
            ctx.beginPath();
            ctx.moveTo(a1.x, a1.y);
            ctx.lineTo(a2.x, a2.y);
            ctx.stroke();
          }
        }
      }

      if (window.requestAnimationFrame) {
        rafId = window.requestAnimationFrame(frame);
      }
    }

    function start() {
      if (!rafId && !document.hidden && window.requestAnimationFrame) {
        lastTime = 0;
        rafId = window.requestAnimationFrame(frame);
      }
    }

    resize();
    start();

    window.addEventListener("resize", resize, { passive: true });
    document.addEventListener("visibilitychange", function () {
      if (document.hidden && rafId && window.cancelAnimationFrame) {
        window.cancelAnimationFrame(rafId);
        rafId = 0;
      } else if (!document.hidden) {
        start();
      }
    });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", initAmbientCanvas, { once: true });
  } else {
    initAmbientCanvas();
  }
})();
