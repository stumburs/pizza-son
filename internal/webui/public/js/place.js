"use strict";

(function () {
  var viewport = document.getElementById("placeViewport");
  var canvas = document.getElementById("placeCanvas");
  var ctx = canvas.getContext("2d", { alpha: false });

  var baseCanvas = document.createElement("canvas");
  var baseCtx = baseCanvas.getContext("2d", { alpha: false });

  var pillEl = document.getElementById("placePill");
  var selectedOutline = document.getElementById("placeSelectedOutline");
  var startBtn = document.getElementById("placeStart");
  var toolbar = document.getElementById("placeToolbar");
  var cancelBtn = document.getElementById("placeCancel");
  var confirmBtn = document.getElementById("placeConfirm");

  var W = canvas.width;
  var H = canvas.height;
  baseCanvas.width = W;
  baseCanvas.height = H;

  var swatches = Array.prototype.slice.call(document.querySelectorAll(".place-swatch"));
  var palette = [];
  var selectedColor = 27;
  var selection = null;
  var me = null;
  var ready = false;
  var placing = false;
  var cooldownKnown = false;
  var cooldownMs = 60000;
  var nextPlaceAt = 0;
  var pending = [];
  var snapshotGeneration = 0;
  var initialSnapshotStarted = false;
  var firstHello = true;
  var stream = null;
  var pillNotice = null;
  var pillNoticeTimer = null;

  // Camera: the canvas coordinate shown at the center of the viewport, plus
  // the number of CSS pixels per canvas pixel.
  var zoom = 1;
  var minZoom = 0.001;
  var maxZoom = 32;
  var centerX = W / 2;
  var centerY = H / 2;
  var viewW = 1;
  var viewH = 1;

  var pointers = new Map();
  var gesture = null;
  var cameraAnim = null;

  var LS_COLOR = "place.color.v2";

  function clamp(value, min, max) {
    return value < min ? min : value > max ? max : value;
  }

  function colorHex(index) {
    return palette[index] ? palette[index].hex : "#898D90";
  }

  // ---------------------------------------------------------------- audio
  // Short synthesized effects, so there are no audio assets to load.

  var audioCtx = null;

  function soundContext() {
    if (!audioCtx) {
      var Ctor = window.AudioContext || window.webkitAudioContext;
      if (!Ctor) return null;
      try {
        audioCtx = new Ctor();
      } catch (e) {
        return null;
      }
    }
    if (audioCtx.state === "suspended") {
      try {
        var resumed = audioCtx.resume();
        if (resumed && resumed.catch) resumed.catch(function () {});
      } catch (e) {}
    }
    return audioCtx;
  }

  function playTone(ctx, freq, delay, duration, volume, type, slideTo) {
    var start = ctx.currentTime + delay;
    var end = start + duration;
    var osc = ctx.createOscillator();
    var gain = ctx.createGain();

    osc.type = type;
    osc.frequency.setValueAtTime(freq, start);
    if (slideTo) {
      osc.frequency.exponentialRampToValueAtTime(slideTo, end);
    }

    gain.gain.setValueAtTime(0.0001, start);
    gain.gain.exponentialRampToValueAtTime(volume, start + 0.012);
    gain.gain.exponentialRampToValueAtTime(0.0001, end);

    osc.connect(gain);
    gain.connect(ctx.destination);
    osc.start(start);
    osc.stop(end + 0.02);
  }

  function playSound(name) {
    var ctx = soundContext();
    if (!ctx) return;
    try {
      if (name === "open") {
        playTone(ctx, 440, 0, 0.07, 0.045, "sine");
        playTone(ctx, 660, 0.06, 0.08, 0.045, "sine");
      } else if (name === "close") {
        playTone(ctx, 660, 0, 0.07, 0.045, "sine");
        playTone(ctx, 440, 0.06, 0.08, 0.045, "sine");
      } else if (name === "pick") {
        playTone(ctx, 880, 0, 0.055, 0.04, "triangle", 1040);
      } else if (name === "place") {
        playTone(ctx, 190, 0, 0.15, 0.07, "sine", 95);
        playTone(ctx, 760, 0, 0.045, 0.04, "triangle");
      } else if (name === "click") {
        playTone(ctx, 620, 0, 0.055, 0.04, "triangle", 480);
      }
    } catch (e) {}
  }

  function readPalette() {
    swatches.forEach(function (button) {
      palette[parseInt(button.dataset.color, 10)] = {
        name: button.dataset.name || "",
        hex: button.dataset.hex || "#898D90"
      };
    });
  }

  function restoreColor() {
    var stored = null;
    try { stored = localStorage.getItem(LS_COLOR); } catch (e) {}
    var index = stored === null ? 27 : parseInt(stored, 10);
    if (!palette[index]) index = 27;
    if (!palette[index]) index = 0;
    selectColor(index, false);
  }

  function selectColor(index, persist) {
    if (!palette[index]) return;
    selectedColor = index;
    swatches.forEach(function (button) {
      button.classList.toggle("selected", parseInt(button.dataset.color, 10) === index);
    });
    if (persist) {
      playSound("pick");
      try { localStorage.setItem(LS_COLOR, String(index)); } catch (e) {}
    }
    if (selection) {
      selection.color = index;
      renderVisible();
    }
  }

  // ---------------------------------------------------------------- camera

  function measure() {
    viewW = viewport.clientWidth || 1;
    viewH = viewport.clientHeight || 1;
  }

  function fitZoom() {
    return Math.min(viewW / W, viewH / H);
  }

  function clampCenter() {
    // Panning stops once the view center reaches a canvas edge, so the canvas
    // is never lost entirely. That is also what lets the view center on an
    // edge pixel at the fully zoomed-out framing.
    centerX = clamp(centerX, 0, W);
    centerY = clamp(centerY, 0, H);
  }

  // The pixel under the center of the viewport is the selection. Panning and
  // zooming therefore move the selection with the camera.
  function syncSelectionToCenter() {
    var point = viewCenterPixel();
    if (selection && selection.x === point.x && selection.y === point.y) {
      selection.color = selectedColor;
      return;
    }
    selection = { x: point.x, y: point.y, color: selectedColor };
    renderVisible();
    updateConfirmState();
  }

  function applyView() {
    var tx = viewW / 2 - centerX * zoom;
    var ty = viewH / 2 - centerY * zoom;
    canvas.style.transform = "translate(" + tx + "px, " + ty + "px) scale(" + zoom + ")";
    canvas.style.imageRendering = zoom < 1 ? "auto" : "pixelated";
    syncSelectionToCenter();
    updateOutlines();
    updatePill();
  }

  function viewCenterPixel() {
    return {
      x: clamp(Math.floor(centerX), 0, W - 1),
      y: clamp(Math.floor(centerY), 0, H - 1)
    };
  }

  function screenToCanvas(clientX, clientY) {
    var rect = viewport.getBoundingClientRect();
    if (!rect.width || !rect.height) return null;
    var x = centerX + (clientX - rect.left - viewW / 2) / zoom;
    var y = centerY + (clientY - rect.top - viewH / 2) / zoom;
    if (x < 0 || x >= W || y < 0 || y >= H) return null;
    return { x: x, y: y };
  }

  function positionOutline(el, point) {
    if (!point) {
      el.hidden = true;
      return;
    }
    var size = Math.max(zoom, 1);
    var left = viewW / 2 + (point.x - centerX) * zoom;
    var top = viewH / 2 + (point.y - centerY) * zoom;
    if (zoom < 1) {
      // A sub-pixel canvas pixel is marked with a 1px ring centered on it.
      left += (zoom - 1) / 2;
      top += (zoom - 1) / 2;
    }
    el.style.left = left + "px";
    el.style.top = top + "px";
    el.style.width = size + "px";
    el.style.height = size + "px";
    el.hidden = false;
  }

  function updateOutlines() {
    positionOutline(selectedOutline, toolbar.hidden ? null : selection);
  }

  function updatePill() {
    if (pillNotice && Date.now() < pillNotice.until) {
      pillEl.textContent = pillNotice.text;
      return;
    }

    var point = selection || viewCenterPixel();
    var text = "(" + point.x + ", " + point.y + ") " + (Math.round(zoom * 10) / 10).toFixed(1) + "x";
    if (cooldownKnown && nextPlaceAt > Date.now()) {
      text += " · " + formatClock((nextPlaceAt - Date.now()) / 1000);
    }
    pillEl.textContent = text;
  }

  function showNotice(text) {
    var now = Date.now();
    pillNotice = { text: text, until: now + 2600 };
    updatePill();
    if (pillNoticeTimer) window.clearTimeout(pillNoticeTimer);
    pillNoticeTimer = window.setTimeout(function () {
      pillNotice = null;
      pillNoticeTimer = null;
      updatePill();
    }, 2600);
  }

  function cancelCameraAnimation() {
    if (cameraAnim) {
      window.cancelAnimationFrame(cameraAnim);
      cameraAnim = null;
    }
  }

  function animateCenterTo(x, y) {
    cancelCameraAnimation();
    var targetX = x + 0.5;
    var targetY = y + 0.5;
    var startX = centerX;
    var startY = centerY;
    var started = window.performance.now();

    function step(now) {
      var t = Math.min(1, (now - started) / 180);
      var eased = 1 - Math.pow(1 - t, 3);
      centerX = startX + (targetX - startX) * eased;
      centerY = startY + (targetY - startY) * eased;
      clampCenter();
      applyView();
      if (t < 1) {
        cameraAnim = window.requestAnimationFrame(step);
      } else {
        cameraAnim = null;
      }
    }

    if (window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      centerX = targetX;
      centerY = targetY;
      clampCenter();
      applyView();
      return;
    }
    cameraAnim = window.requestAnimationFrame(step);
  }

  function zoomAt(nextZoom, clientX, clientY) {
    var rect = viewport.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    var cx = clientX - rect.left;
    var cy = clientY - rect.top;
    var clamped = clamp(nextZoom, minZoom, maxZoom);
    if (Math.abs(clamped - zoom) < 0.0001) return;

    var canvasX = centerX + (cx - viewW / 2) / zoom;
    var canvasY = centerY + (cy - viewH / 2) / zoom;
    zoom = clamped;
    centerX = canvasX - (cx - viewW / 2) / zoom;
    centerY = canvasY - (cy - viewH / 2) / zoom;
    clampCenter();
    applyView();
  }

  function onResize() {
    var wasFit = Math.abs(zoom - minZoom) < 0.001;
    measure();
    minZoom = fitZoom();
    if (wasFit) {
      zoom = minZoom;
      centerX = W / 2;
      centerY = H / 2;
    } else if (zoom < minZoom) {
      zoom = minZoom;
    }
    clampCenter();
    applyView();
  }

  // ------------------------------------------------------------- canvas

  function drawBaseEvent(event) {
    if (!event || !palette[event.color]) return;
    baseCtx.fillStyle = palette[event.color].hex;
    baseCtx.fillRect(event.x, event.y, 1, 1);
  }

  function previewVisible() {
    return !toolbar.hidden;
  }

  function renderVisible() {
    ctx.imageSmoothingEnabled = false;
    ctx.drawImage(baseCanvas, 0, 0);
    if (selection && previewVisible()) {
      ctx.fillStyle = colorHex(selection.color);
      ctx.fillRect(selection.x, selection.y, 1, 1);
    }
  }

  function bitmapFromBlob(blob) {
    if (window.createImageBitmap) {
      return window.createImageBitmap(blob);
    }
    return new Promise(function (resolve, reject) {
      var image = new Image();
      var url = URL.createObjectURL(blob);
      image.onload = function () {
        URL.revokeObjectURL(url);
        resolve(image);
      };
      image.onerror = function (error) {
        URL.revokeObjectURL(url);
        reject(error);
      };
      image.src = url;
    });
  }

  function loadSnapshot() {
    var generation = ++snapshotGeneration;
    ready = false;
    pending = [];
    updateConfirmState();

    fetch("/api/place/canvas.png", { cache: "no-store", credentials: "same-origin" })
      .then(function (response) {
        if (!response.ok) throw new Error("canvas " + response.status);
        var revision = parseInt(response.headers.get("X-Place-Revision") || "0", 10) || 0;
        return response.blob().then(function (blob) {
          return { blob: blob, revision: revision };
        });
      })
      .then(function (snapshot) {
        return bitmapFromBlob(snapshot.blob).then(function (bitmap) {
          return { bitmap: bitmap, revision: snapshot.revision };
        });
      })
      .then(function (snapshot) {
        if (generation !== snapshotGeneration) {
          if (snapshot.bitmap.close) snapshot.bitmap.close();
          return;
        }
        baseCtx.imageSmoothingEnabled = false;
        baseCtx.fillStyle = "#FFFFFF";
        baseCtx.fillRect(0, 0, W, H);
        baseCtx.drawImage(snapshot.bitmap, 0, 0, W, H);
        if (snapshot.bitmap.close) snapshot.bitmap.close();

        var replay = pending
          .filter(function (event) { return event.rev > snapshot.revision; })
          .sort(function (a, b) { return a.rev - b.rev; });
        pending = [];
        replay.forEach(drawBaseEvent);
        renderVisible();
        ready = true;
        updateConfirmState();
      })
      .catch(function () {
        if (generation !== snapshotGeneration) return;
        ready = false;
        updateConfirmState();
        window.setTimeout(loadSnapshot, 2500);
      });
  }

  function ensureSnapshot() {
    if (initialSnapshotStarted) return;
    initialSnapshotStarted = true;
    loadSnapshot();
  }

  function applyPixel(event) {
    if (!event || !palette[event.color]) return;
    drawBaseEvent(event);
    renderVisible();
    updateOutlines();
  }

  // ------------------------------------------------------------- selection

  function updateConfirmState() {
    var cooling = cooldownKnown && Date.now() < nextPlaceAt;
    confirmBtn.disabled = !selection || placing || !ready || cooling;
  }

  function openToolbar(withSound) {
    var wasHidden = toolbar.hidden;
    toolbar.hidden = false;
    startBtn.hidden = true;
    renderVisible();
    updateOutlines();
    updateConfirmState();
    if (withSound && wasHidden) playSound("open");
  }

  function closeToolbar(withSound) {
    var wasOpen = !toolbar.hidden;
    toolbar.hidden = true;
    startBtn.hidden = false;
    renderVisible();
    updateOutlines();
    updateConfirmState();
    if (withSound && wasOpen) playSound("close");
  }

  function selectPixel(x, y) {
    if (placing) return;
    if (x < 0 || x >= W || y < 0 || y >= H) return;
    var wasHidden = toolbar.hidden;
    openToolbar(false);
    playSound(wasHidden ? "open" : "click");
    animateCenterTo(x, y);
  }

  // -------------------------------------------------------------- pointers

  function onPointerDown(event) {
    if (event.pointerType === "mouse" && event.button !== 0) return;

    cancelCameraAnimation();

    try { viewport.setPointerCapture(event.pointerId); } catch (e) {}
    pointers.set(event.pointerId, { x: event.clientX, y: event.clientY });
    viewport.classList.add("is-panning");

    if (pointers.size === 1) {
      gesture = {
        kind: "pan",
        id: event.pointerId,
        startX: event.clientX,
        startY: event.clientY,
        startCenterX: centerX,
        startCenterY: centerY,
        moved: false
      };
    } else if (pointers.size === 2) {
      gesture = startPinch();
    }
  }

  function startPinch() {
    var points = Array.prototype.slice.call(pointers.values()).slice(0, 2);
    var rect = viewport.getBoundingClientRect();
    var midX = (points[0].x + points[1].x) / 2 - rect.left;
    var midY = (points[0].y + points[1].y) / 2 - rect.top;
    return {
      kind: "pinch",
      startDistance: Math.max(1, Math.hypot(points[0].x - points[1].x, points[0].y - points[1].y)),
      startZoom: zoom,
      anchorX: centerX + (midX - viewW / 2) / zoom,
      anchorY: centerY + (midY - viewH / 2) / zoom
    };
  }

  function updatePinch() {
    if (pointers.size < 2) return;
    var points = Array.prototype.slice.call(pointers.values()).slice(0, 2);
    var rect = viewport.getBoundingClientRect();
    var distance = Math.max(1, Math.hypot(points[0].x - points[1].x, points[0].y - points[1].y));
    var midX = (points[0].x + points[1].x) / 2 - rect.left;
    var midY = (points[0].y + points[1].y) / 2 - rect.top;

    zoom = clamp(gesture.startZoom * (distance / gesture.startDistance), minZoom, maxZoom);
    centerX = gesture.anchorX - (midX - viewW / 2) / zoom;
    centerY = gesture.anchorY - (midY - viewH / 2) / zoom;
    clampCenter();
    applyView();
  }

  function onPointerMove(event) {
    if (pointers.has(event.pointerId)) {
      pointers.set(event.pointerId, { x: event.clientX, y: event.clientY });
    }

    if (gesture && gesture.kind === "pan" && event.pointerId === gesture.id) {
      var dx = event.clientX - gesture.startX;
      var dy = event.clientY - gesture.startY;
      if (!gesture.moved && Math.abs(dx) + Math.abs(dy) > 4) {
        gesture.moved = true;
      }
      if (gesture.moved) {
        centerX = gesture.startCenterX - dx / zoom;
        centerY = gesture.startCenterY - dy / zoom;
        clampCenter();
        applyView();
        if (event.cancelable) event.preventDefault();
        return;
      }
    } else if (gesture && gesture.kind === "pinch") {
      if (event.cancelable) event.preventDefault();
      updatePinch();
      return;
    }
  }

  function onPointerUp(event, cancelled) {
    var wasPan = gesture && gesture.kind === "pan" && gesture.id === event.pointerId;
    var wasPanClick = wasPan && !gesture.moved && !cancelled;

    pointers.delete(event.pointerId);
    try { viewport.releasePointerCapture(event.pointerId); } catch (e) {}

    if (wasPanClick && pointers.size === 0) {
      var point = screenToCanvas(event.clientX, event.clientY);
      if (point) {
        selectPixel(Math.floor(point.x), Math.floor(point.y));
      }
    }

    if (pointers.size === 1) {
      var remaining = pointers.entries().next().value;
      gesture = {
        kind: "pan",
        id: remaining[0],
        startX: remaining[1].x,
        startY: remaining[1].y,
        startCenterX: centerX,
        startCenterY: centerY,
        moved: true
      };
    } else if (pointers.size === 0) {
      gesture = null;
      viewport.classList.remove("is-panning");
    }
  }

  function onWheel(event) {
    event.preventDefault();
    cancelCameraAnimation();
    var factor = Math.exp(-event.deltaY * 0.0015);
    factor = clamp(factor, 0.5, 2);
    zoomAt(zoom * factor, event.clientX, event.clientY);
  }

  // -------------------------------------------------------------- cooldown

  function formatClock(totalSeconds) {
    totalSeconds = Math.max(0, Math.ceil(totalSeconds));
    var minutes = Math.floor(totalSeconds / 60);
    var seconds = totalSeconds % 60;
    return minutes + ":" + (seconds < 10 ? "0" : "") + seconds;
  }

  function updateCooldown() {
    updateConfirmState();
    updatePill();
  }

  function applyCooldown(nextAtMs, serverNowMs) {
    cooldownKnown = true;
    if (!nextAtMs) {
      nextPlaceAt = 0;
    } else {
      var offset = typeof serverNowMs === "number" && serverNowMs > 0
        ? serverNowMs - Date.now()
        : 0;
      nextPlaceAt = nextAtMs - offset;
    }
    updateCooldown();
  }

  // --------------------------------------------------------------- network

  function handlePixelEvent(event) {
    if (!ready) {
      if (pending.length < 10000) pending.push(event);
      return;
    }
    applyPixel(event);
  }

  function connectStream() {
    if (!window.EventSource) return;

    stream = new EventSource("/api/place/stream");
    stream.onmessage = function (message) {
      var payload;
      try {
        payload = JSON.parse(message.data);
      } catch (e) {
        return;
      }

      if (payload.type === "hello") {
        applyCooldown(payload.next_place_at_ms, payload.server_time_ms);
        if (firstHello) {
          firstHello = false;
          ensureSnapshot();
        } else {
          loadSnapshot();
        }
        return;
      }

      if (payload.type === "pixel" && payload.event) {
        handlePixelEvent(payload.event);
        if (me && payload.event.user === me.id) {
          // Keep other tabs of the same visitor in sync with the cooldown.
          applyCooldown(Date.now() + cooldownMs, Date.now());
        }
      }
    };
  }

  function confirmPlacement() {
    if (!selection || placing) return;
    if (!ready) {
      showNotice("Canvas is still loading");
      return;
    }
    if (cooldownKnown && Date.now() < nextPlaceAt) {
      return;
    }

    var chosen = { x: selection.x, y: selection.y, color: selection.color };
    placing = true;
    updateConfirmState();

    fetch("/api/place/pixel", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ x: chosen.x, y: chosen.y, color: chosen.color })
    })
      .then(function (response) {
        return response.json().catch(function () { return {}; }).then(function (data) {
          return { response: response, data: data };
        });
      })
      .then(function (result) {
        if (result.response.status === 429) {
          if (result.data.next_place_at_ms) {
            applyCooldown(result.data.next_place_at_ms, result.data.server_time_ms);
          }
          return;
        }
        if (!result.response.ok) {
          throw new Error("place " + result.response.status);
        }

        if (result.data.event) {
          applyPixel(result.data.event);
        }
        if (result.data.next_place_at_ms) {
          applyCooldown(result.data.next_place_at_ms, result.data.server_time_ms);
        }
        playSound("place");
        closeToolbar(false);
      })
      .catch(function () {
        showNotice("Could not place pixel");
      })
      .then(function () {
        placing = false;
        updateConfirmState();
      });
  }

  function loadMe() {
    return fetch("/api/place/me", { cache: "no-store", credentials: "same-origin" })
      .then(function (response) {
        if (!response.ok) throw new Error("me " + response.status);
        return response.json();
      })
      .then(function (data) {
        me = data.user || null;
        if (data.cooldown_ms) {
          cooldownMs = data.cooldown_ms;
        }
        applyCooldown(data.next_place_at_ms, data.server_time_ms);
      });
  }

  // ------------------------------------------------------------------ init

  function isButton(target) {
    return !!(target && target.closest && target.closest("button"));
  }

  function init() {
    readPalette();

    ctx.imageSmoothingEnabled = false;
    baseCtx.imageSmoothingEnabled = false;
    baseCtx.fillStyle = "#FFFFFF";
    baseCtx.fillRect(0, 0, W, H);
    renderVisible();

    measure();
    minZoom = fitZoom();
    zoom = minZoom;
    centerX = W / 2;
    centerY = H / 2;
    clampCenter();
    applyView();

    restoreColor();
    updatePill();

    swatches.forEach(function (button) {
      button.addEventListener("click", function () {
        selectColor(parseInt(button.dataset.color, 10), true);
      });
    });

    startBtn.addEventListener("click", function () { openToolbar(true); });
    cancelBtn.addEventListener("click", function () { closeToolbar(true); });
    confirmBtn.addEventListener("click", confirmPlacement);

    viewport.addEventListener("pointerdown", onPointerDown);
    viewport.addEventListener("pointermove", onPointerMove);
    viewport.addEventListener("pointerup", function (event) { onPointerUp(event, false); });
    viewport.addEventListener("pointercancel", function (event) { onPointerUp(event, true); });
    viewport.addEventListener("wheel", onWheel, { passive: false });

    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape") {
        if (!toolbar.hidden) {
          closeToolbar(true);
        }
        return;
      }
      if (event.key === "Enter" && !toolbar.hidden && !isButton(event.target)) {
        event.preventDefault();
        confirmPlacement();
      }
    });

    window.addEventListener("resize", onResize);
    if (window.ResizeObserver) {
      new ResizeObserver(onResize).observe(viewport);
    }

    window.setInterval(updateCooldown, 250);
    updateCooldown();

    ensureSnapshot();
    loadMe().then(connectStream, connectStream);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
