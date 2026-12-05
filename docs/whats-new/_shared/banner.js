"use strict";

const theme = new URLSearchParams(window.location.hash.slice(1));
const root = document.documentElement;
const mode = theme.get("mode");
if (mode === "light" || mode === "dark") root.dataset.mode = mode;

for (const name of ["bg", "fg", "muted", "line", "accent"]) {
  const color = theme.get(name);
  if (color && /^[0-9a-f]{6}$/.test(color)) root.style.setProperty(`--bn-${name}`, `#${color}`);
}

if (window.parent !== window) {
  const readerKeys = new Set(["Escape", "ArrowLeft", "ArrowRight"]);
  window.addEventListener("keydown", (event) => {
    if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    if (!readerKeys.has(event.key)) return;
    event.preventDefault();
    window.parent.postMessage({ source: "hexokit-whats-new", type: "key", key: event.key }, "*");
  });
}

const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
const videos = document.querySelectorAll("video");
if (videos.length > 0) {
  const updatePlayback = () => {
    for (const video of videos) {
      if (motion.matches) {
        video.pause();
        video.load();
      } else {
        video.play().catch(() => { /* The poster remains visible when playback is unavailable. */ });
      }
    }
  };
  motion.addEventListener("change", updatePlayback);
  updatePlayback();
}
