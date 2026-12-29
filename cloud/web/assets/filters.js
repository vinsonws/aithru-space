// The six console filters share one floating list so it can clear sticky headers.
const menu = document.querySelector("#filter-menu");
const list = menu.querySelector('[role="listbox"]');
const search = menu.querySelector("input");
const empty = menu.querySelector('[role="status"]');
let current, active;

function positionMenu() {
  if (!current) return;
  const box = current.trigger.getBoundingClientRect();
  const view = window.visualViewport;
  const top = (view?.offsetTop || 0) + 10;
  const bottom = top + (view?.height || innerHeight) - 20;
  if (box.bottom < top || box.top > bottom || !box.width) return closeFilter();
  const below = bottom - box.bottom - 6;
  const above = box.top - top - 6;
  const flip = below < 220 && above > below;
  menu.style.maxHeight = Math.max(0, flip ? above : below) + "px";
  menu.style.minWidth = box.width + "px";
  menu.style.left = Math.max(10, Math.min(innerWidth - 10, box.right) - menu.offsetWidth) + "px";
  menu.style.top = (flip ? box.top - menu.offsetHeight - 6 : box.bottom + 6) + "px";
}

export function closeFilter(restoreFocus = false) {
  if (!current) return;
  const { trigger } = current;
  current = active = null;
  menu.hidden = true;
  trigger.setAttribute("aria-expanded", "false");
  search.removeAttribute("aria-activedescendant");
  list.removeAttribute("aria-activedescendant");
  list.replaceChildren();
  if (restoreFocus) trigger.focus({ preventScroll: true });
}

function highlight(option) {
  active?.removeAttribute("data-active");
  active = option;
  const focus = current.searchable ? search : list;
  if (!option) return focus.removeAttribute("aria-activedescendant");
  option.dataset.active = "";
  focus.setAttribute("aria-activedescendant", option.id);
  option.scrollIntoView({ block: "nearest" });
}

function renderChoices() {
  if (!current) return;
  const { choices, trigger } = current;
  const query = search.value.trim().toLowerCase();
  const rows = [];
  let selected;
  for (const choice of choices) {
    if (query && ![choice.label, choice.detail].some(s => s?.toLowerCase().includes(query))) continue;
    const row = document.createElement("div");
    row.id = "filter-option-" + rows.length;
    row.setAttribute("role", "option");
    row.dataset.value = choice.value;
    row.setAttribute("aria-selected", String(choice.value === trigger.value));
    if (choice.value === trigger.value) selected = row;
    renderLabel(row, choice);
    if (choice.detail) {
      const detail = document.createElement("small");
      detail.textContent = choice.detail;
      row.append(detail);
      row.title = choice.label + " · " + choice.detail;
    }
    rows.push(row);
  }
  list.replaceChildren(...rows);
  empty.hidden = rows.length > 0;
  positionMenu();
  highlight(query ? rows[0] : selected || rows[0]);
}

function renderLabel(node, choice) {
  const text = document.createElement("span");
  text.textContent = choice?.label || "暂无组织";
  node.replaceChildren(text);
  if (choice?.symbol) node.prepend(choice.symbol.cloneNode(true));
}

function openFilter(filter) {
  closeFilter();
  current = filter;
  const { trigger, searchable, label } = filter;
  search.value = "";
  search.parentElement.hidden = !searchable;
  trigger.setAttribute("aria-expanded", "true");
  list.setAttribute("aria-label", label);
  menu.hidden = false;
  renderChoices();
  (searchable ? search : list).focus({ preventScroll: true });
}

function choose(row) {
  if (!row) return;
  const { trigger, set } = current;
  const value = row.dataset.value;
  closeFilter(true);
  if (value !== trigger.value) {
    set(value);
    trigger.dispatchEvent(new Event("change", { bubbles: true }));
  }
}

search.oninput = renderChoices;
list.onclick = event => choose(event.target.closest('[role="option"]'));
menu.onkeydown = event => {
  if (event.isComposing) return;
  const { key } = event;
  if (key === "Tab") return closeFilter(true);
  if (key === "Escape") closeFilter(true);
  else if (key === "Enter" || (key === " " && event.target === list)) choose(active);
  else if (key === "ArrowDown") highlight(active?.nextElementSibling || list.firstElementChild);
  else if (key === "ArrowUp") highlight(active?.previousElementSibling || list.lastElementChild);
  else if (event.target === list && key === "Home") highlight(list.firstElementChild);
  else if (event.target === list && key === "End") highlight(list.lastElementChild);
  else return;
  event.preventDefault();
};
function dismissOutside(event) {
  if (current && !menu.contains(event.target) && !current.trigger.contains(event.target)) closeFilter();
}
document.addEventListener("pointerdown", dismissOutside);
document.addEventListener("focusin", dismissOutside);
// Scrolling a control into view can finish just after its click event.
document.querySelector(".admin-main").addEventListener("scroll", positionMenu);
window.addEventListener("resize", positionMenu);
window.visualViewport?.addEventListener("resize", positionMenu);
window.visualViewport?.addEventListener("scroll", positionMenu);

export function createFilter(trigger, choices = [], searchable = false) {
  const label = trigger.getAttribute("aria-label");
  const filter = { trigger, label, choices, searchable, set, replace };
  function set(value) {
    const choice = filter.choices.find(item => item.value === value) || filter.choices[0];
    trigger.value = choice?.value ?? "";
    renderLabel(trigger, choice);
    trigger.title = choice?.label || "暂无组织";
    trigger.setAttribute("aria-label", label + "，" + trigger.title);
  }
  function replace(items, value = trigger.value) {
    if (current === filter) closeFilter();
    filter.choices = items;
    set(value);
  }
  trigger.setAttribute("aria-controls", list.id);
  trigger.setAttribute("aria-haspopup", "listbox");
  trigger.setAttribute("aria-expanded", "false");
  trigger.onclick = () => current === filter ? closeFilter(true) : openFilter(filter);
  trigger.onkeydown = event => {
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      openFilter(filter);
    }
  };
  set(trigger.value);
  return filter;
}
