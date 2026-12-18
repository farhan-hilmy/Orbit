// Apply the saved theme before first paint to avoid a flash.
(function () {
  try {
    var t = localStorage.getItem("orbit.theme") || "system";
    if (t === "system") t = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
    document.documentElement.dataset.theme = t;
  } catch (e) {}
})();
