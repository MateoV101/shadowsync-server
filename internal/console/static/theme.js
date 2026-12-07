"use strict";
try {
  const t = localStorage.getItem("ss-theme");
  if (t === "light" || t === "dark") document.documentElement.dataset.theme = t;
} catch {  }
