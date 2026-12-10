const $$ = (selector) => document.querySelectorAll(selector);
const SYS_DARK = window.matchMedia
  ? window.matchMedia("(prefers-color-scheme: dark)")
  : null;
function readThemeMode() {
  try {
    const v = localStorage.getItem("aithru:theme");
    return v === "light" || v === "dark" || v === "system" ? v : "system";
  } catch (e) {
    return "system";
  }
}
function resolveTheme(mode) {
  return mode === "dark" || (mode === "system" && SYS_DARK && SYS_DARK.matches)
    ? "dark"
    : "light";
}
let themeMode = readThemeMode();
function updateThemeIcon() {
  const p = {
    light:
      '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2m4.93-15.07 1.41 1.41M4.66 19.34l1.41-1.41M2 12h2M20 12h2M6.34 6.34 4.93 4.93M19.07 19.07l-1.41-1.41"/>',
    dark: '<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>',
    system:
      '<rect width="20" height="14" x="2" y="3" rx="2"/><path d="M8 21h8M12 17v4"/>',
  };
  $$(".auth-theme-icon").forEach((box) => {
    box.innerHTML =
      '<svg viewBox="0 0 24 24" aria-hidden="true">' + p[themeMode] + "</svg>";
  });
}
function applyTheme() {
  document.documentElement.classList.toggle(
    "dark",
    resolveTheme(themeMode) === "dark",
  );
  updateThemeIcon();
}
function setThemeMode(mode) {
  themeMode = mode;
  try {
    localStorage.setItem("aithru:theme", mode);
  } catch (e) {}
  applyTheme();
}
if (SYS_DARK && SYS_DARK.addEventListener)
  SYS_DARK.addEventListener("change", () => {
    if (themeMode === "system") applyTheme();
  });
$$("[data-theme-toggle]").forEach((b) =>
  b.addEventListener("click", () =>
    setThemeMode(resolveTheme(themeMode) === "dark" ? "light" : "dark"),
  ),
);

applyTheme();
export { themeMode, setThemeMode };
