import { messages } from './messages.js';

const form = document.querySelector('#login');
const fields = form.elements;

const change = document.querySelector('#change');
const submit = form.querySelector('[type=submit]');
const error = document.querySelector('#error');
const systemTheme = matchMedia('(prefers-color-scheme: dark)');

function saved(key) {
  try { return localStorage.getItem('aithru:' + key); } catch { return null; }
}

function persist(key, value) {
  try { localStorage.setItem('aithru:' + key, value); } catch { /* Use the in-memory selection. */ }
}

const supported = Object.keys(messages);
const browserLocale = supported.find(code => code.split('-')[0] === navigator.language.split('-')[0]);
const storedLocale = saved('locale');
let locale = supported.includes(storedLocale) ? storedLocale : browserLocale || 'en-US';
const storedTheme = saved('theme');
let theme = ['light', 'dark'].includes(storedTheme) ? storedTheme : 'system';
let errorKey = '';
let serverError = '';
let retryAt = 0;
function waitSeconds(response) {
  const value = response.headers.get('Retry-After');
  const seconds = /^\d+$/.test(value || '') ? Number(value) : (Date.parse(value) - Date.now()) / 1000;
  return Number.isFinite(seconds) && seconds > 0 ? Math.ceil(seconds) : 60;
}
function errorText(response, data) {
  const t = messages[locale];
  const code = data.error?.code;
  const id = data.error?.requestId || response.headers.get('X-Request-Id');
  const reason = t[code] || data.error?.message || t.failed;
  return id && (response.status >= 500 || response.status === 429) ? reason + ' · ' + t.requestId + ' ' + id : reason;
}
function countdown() {
  submit.disabled = Date.now() < retryAt;
  renderForm();
  if (submit.disabled) setTimeout(countdown, Math.min(1000, retryAt-Date.now()));
}
function loginFailure(response, data) {
  if (response.status === 429 || data.error?.code === 'AITHRU_AUTH_LOGIN_LOCKED') {
    retryAt = Date.now() + waitSeconds(response)*1000;
  }
  serverError = errorText(response, data);
  if (change.hidden) fields.password.value = '';
  else if (response.status === 401 || data.error?.code === 'STALE_ATTEMPT') {
    attempt = '';
    fields.password.value = fields.newPassword.value = fields.confirmPassword.value = '';
    change.hidden = change.disabled = true;
    fields.credentials.hidden = false;
  } else {
    fields.newPassword.focus();
  }
}
const groups = document.querySelector('#organizations');
let selected = '', attempt = '';
const temp = document.querySelector('#temporary');
let temporaryGrant = false, addition = '';
if (temp) temp.onchange = () => { attempt = ''; };
const notify = () => { try { localStorage.setItem("aithru:login-change", String(Date.now())); } catch {} };
// Cloud embeds only validated, workspace-relative destinations. Carry a
// resource through sign-in only for the organization named by its link.
const targetOrg = groups?.dataset.targetOrg;
function destination(org) {
  if (groups) {
    const next = !targetOrg || targetOrg === org ? groups.dataset.next : '';
    return '/o/' + org + '/space' + (next || '/apps');
  }
  const path = new URLSearchParams(location.search).get('next') || '';
  return /^\/space\/(apps(\/[a-z0-9][a-z0-9._~-]{0,99})?|sharing(\?tab=(links|received))?)$/.test(path) ? path : '/space/apps';
}

function renderForm() {
  const t = messages[locale];
  document.querySelector('#login-title').textContent = change.hidden ? t.title : t.changeTitle;
  document.querySelector('#description').textContent = change.hidden ? t.description : t.changeDescription;
  if (change.hidden) {
    submit.textContent = submit.disabled ? t.submitting : t.submit;
  } else {
    submit.textContent = submit.disabled ? t.changeSubmitting : t.changeSubmit;
  }
  if (Date.now() < retryAt) submit.textContent = t.wait.replace('{seconds}', Math.ceil((retryAt-Date.now())/1000));
  error.textContent = serverError || t[errorKey] || '';
}

function renderPreferences() {
  const t = messages[locale];
  document.documentElement.lang = locale;
  document.documentElement.classList.toggle('dark', theme === 'dark' || (theme === 'system' && systemTheme.matches));
  document.title = t.title + ' · Aithru Space';
  document.querySelectorAll('[data-text]').forEach(el => { el.textContent = t[el.dataset.text]; });
  if (groups) document.querySelector('#invitation').placeholder = t.inviteHint;
  fields.identifier.placeholder = t.identifierPlaceholder;
  document.querySelector('[aria-controls="theme-menu"] use').setAttribute('href', '#' + theme);
  for (const item of document.querySelectorAll('[role=menuitemradio]')) {
    item.setAttribute('aria-checked', String(item.dataset.value === locale || item.dataset.value === theme));
  }
  for (const toggle of document.querySelectorAll('.reveal')) {
    toggle.setAttribute('aria-label', toggle.previousElementSibling.type === 'text' ? t.hidePassword : t.showPassword);
  }
  renderForm();
}

for (const preference of document.querySelectorAll('.preference')) {
  const trigger = preference.querySelector('[aria-haspopup]');
  const menu = preference.querySelector('[role=menu]');
  const items = [...menu.querySelectorAll('button')];
  function setOpen(open) {
    menu.hidden = !open;
    trigger.setAttribute('aria-expanded', String(open));
    if (open) menu.querySelector('[aria-checked=true]').focus();
  }

  trigger.addEventListener('click', () => setOpen(menu.hidden));
  trigger.addEventListener('keydown', event => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      setOpen(true);
    }
  });
  menu.addEventListener('keydown', event => {
    const index = items.indexOf(document.activeElement);
    switch (event.key) {
      case 'Escape': setOpen(false); trigger.focus(); break;
      case 'Home': items[0].focus(); break;
      case 'End': items.at(-1).focus(); break;
      case 'ArrowDown': items[(index + 1) % items.length].focus(); break;
      case 'ArrowUp': items[(index + items.length - 1) % items.length].focus(); break;
      default: return;
    }
    event.preventDefault();
  });
  for (const item of items) {
    item.addEventListener('click', () => {
      if (menu.id === 'language-menu') {
        locale = item.dataset.value;
        persist('locale', locale);
      } else {
        theme = item.dataset.value;
        persist('theme', theme);
      }
      renderPreferences();
      setOpen(false);
      trigger.focus();
    });
  }
  preference.addEventListener('focusout', event => {
    if (!preference.contains(event.relatedTarget)) setOpen(false);
  });
  document.addEventListener('pointerdown', event => {
    if (!preference.contains(event.target)) setOpen(false);
  });
}

for (const toggle of document.querySelectorAll('.reveal')) {
  toggle.addEventListener('click', () => {
    const input = toggle.previousElementSibling;
    const show = input.type === 'password';
    input.type = show ? 'text' : 'password';
    toggle.setAttribute('aria-pressed', String(show));
    toggle.setAttribute('aria-label', show ? messages[locale].hidePassword : messages[locale].showPassword);
    toggle.querySelector('use').setAttribute('href', show ? '#eye' : '#eye-off');
  });
}

function post(url, body) {
  return fetch(url, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body)
  });
}

form.addEventListener('submit', event => {
  event.preventDefault();
  if (navigator.locks) void navigator.locks.request('aithru-sign-in', {ifAvailable:true}, lock => {
    if (lock) return signIn();
    error.textContent = messages[locale].STALE_ATTEMPT;
  });
  else void signIn();
});

async function signIn() {
  if (submit.disabled) return;
  serverError = '';
  const body = { identifier: fields.identifier.value, password: fields.password.value };
  if (!change.hidden) {
    if (fields.newPassword.value !== fields.confirmPassword.value) {
      errorKey = 'passwordMismatch';
      renderForm();
      fields.confirmPassword.focus();
      return;
    }
    body.newPassword = fields.newPassword.value;
  }
  errorKey = '';
  if (groups) groups.inert = temp.disabled = true;
  submit.disabled = true;
  fields.credentials.disabled = true;
  renderForm();
  try {
    if (groups) {
      if (!selected) return;
      if (!attempt) {
        // A login page may have been idle longer than the short confirmation cookie.
        const ready = await fetch('/api/organizations',{cache:'no-store'});
        if (!ready.ok) throw new Error();
        const state = await ready.json();
        if (state.current) {
          location.reload();
          return;
        }
        const fresh = state.organizations.find(o=>o.org===selected);
        if (fresh?.temporary) temp.checked = temporaryGrant = true;
        const choice = {org:selected,temporary:temp.checked,addition:addition || fresh?.addition};
        let start = await post('/api/auth/start',choice);
        let result = await start.json();
        const previous = start.headers.get('X-Space-Previous-Attempt');
        if (start.status===409 && result.error?.code==='LOGIN_UNCONFIRMED' && previous) {
          if (!confirm(messages[locale].replaceLogin)) {
            fields.password.value = '';
            return;
          }
          start = await post('/api/auth/start',{...choice,replaceAttempt:previous});
          result = await start.json();
        }
        if (!start.ok) {
          loginFailure(start,result);
          return;
        }
        attempt = result.attempt;
        if (temp.checked && fresh?.addition) temporaryGrant = true;
      }
      body.attempt = attempt;
      body.org = selected;
    }
    const response = await post(form.action, body);
    if (response.status === 204 && groups) {
      if (!temp.checked && !temporaryGrant) persist('lastOrg',selected);
      notify();
      location.replace(destination(selected));
      return;
    }
    const data = await response.json();
    if (!groups && response.ok && !data.mfaRequired && data.user?.id && data.currentOrg?.id) {
      notify();
      location.replace(destination());
      return;
    }
    const code = data.mfaRequired ? 'mfa' : data.error?.code;
    if (code === 'STALE_ATTEMPT') {
      attempt = '';
      form.reset();
      change.hidden = change.disabled = true;
      fields.credentials.hidden = false;
    }
    if (!data.mfaRequired && code !== 'AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED') loginFailure(response,data);
    if (code === 'AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED') {
      fields.credentials.hidden = fields.credentials.disabled = true;
      change.hidden = change.disabled = false;
      fields.newPassword.focus();
    } else {
      errorKey = Object.hasOwn(messages[locale], code) ? code : 'failed';
    }
  } catch {
    attempt = '';
    if (change.hidden) fields.password.value = '';
    errorKey = 'network';
  } finally {
    fields.credentials.disabled = !change.hidden;
    if (groups) {
      groups.inert = false;
      temp.disabled = temporaryGrant;
      if (temporaryGrant) temp.checked = true;
    }
    countdown();
  }
}

systemTheme.addEventListener('change', renderPreferences);
renderPreferences();

if (groups) {
  const t = key => messages[locale][key];
  const add = document.querySelector('#addOrg');
  const message = document.querySelector('#orgError');
  const input = document.querySelector('#invitation');
  const invite = new URLSearchParams(location.hash.slice(1)).get('add');
  if (invite) history.replaceState(null, '', location.pathname + location.search);
  let state;
  let addRetryAt = 0;
  function showAddWait() {
    const seconds = Math.ceil((addRetryAt-Date.now())/1000);
    groups.inert = add.inert = seconds > 0;
    message.textContent = seconds > 0 ? t('wait').replace('{seconds}',seconds) : '';
    if (seconds>0) setTimeout(showAddWait,1000);
  }
  const run = async fn => {
    message.textContent = '';
    try { await fn(); } catch (e) { message.textContent = e.message || '连接失败，请稍后重试'; }
  };
  const button = (title, action) => {
    const b = document.createElement('button');
    b.textContent = title;
    b.type = 'button';
    b.onclick = () => run(async () => {
      b.disabled = true;
      try { await action(); } finally { b.disabled = false; }
    });
    return b;
  };
  async function call(path, body, generation) {
    const response = await fetch('/api/' + path, body ? {
      method: 'POST', headers: {'Content-Type':'application/json', ...(generation ? {'X-Space-Generation':generation} : {})},
      body: JSON.stringify(body)
    } : {});
    if (response.status === 204) return;
    const data = await response.json();
    if (response.status===429) {
      addRetryAt = Date.now()+waitSeconds(response)*1000;
      showAddWait();
    }
    if (!response.ok) throw Object.assign(new Error(errorText(response,data)), {status:response.status});
    if (data.localConfirmed === false) alert(t('localPending'));
    return data;
  }
  function pick(org) {
    attempt = '';
    errorKey = serverError = '';
    selected = org.org;
    addition = org.addition || '';
    form.reset();
    temporaryGrant = !!org.temporary;
    temp.checked = temp.disabled = temporaryGrant;
    change.hidden = change.disabled = true;
    fields.credentials.hidden = fields.credentials.disabled = form.hidden = false;
    groups.replaceChildren(button(org.name + ' · ' + org.org + ' · #' + org.reference + '  ▾', list));
    add.hidden = true;
    renderForm();
    fields.identifier.focus();
  }
  function list() {
    temp.disabled = temp.checked = temporaryGrant = false;
    groups.replaceChildren();
    form.hidden = true;
    add.hidden = false;
    if (targetOrg && targetOrg !== state.current) {
      const hint = document.createElement('strong');
      const available = state.organizations.some(org => org.org === targetOrg);
      hint.textContent = t(available ? 'linkTarget' : 'addTarget').replace('{org}', targetOrg);
      groups.append(hint);
    }
    if (state.current) groups.append(button(t('enter')+' '+state.current, () => location.assign(destination(state.current))),
      button(t('signOut'), async () => { await call('auth/logout',{},state.generation);notify();location.reload(); }));
    for (const org of state.organizations) {
      const row = document.createElement('div');
      row.append(button(org.name+' · '+org.org+' · #'+org.reference+' · '+new Date(org.addedAt).toLocaleDateString(locale)+(state.current===org.org?' ✓':''), async () => {
        if (state.current === org.org) return location.assign(destination(org.org));
        if (state.current) {
          if (!confirm(t('switchOrg'))) return;
          await call('auth/logout',{},state.generation); notify(); state = await call('organizations');
          if (!targetOrg || targetOrg !== org.org) history.replaceState(null, "", location.pathname);
        }
        pick(org);
      }), button(t('remove'), async () => {
        if (!confirm(t('forget')+' '+org.name)) return;
        if (state.current === org.org) { await call('auth/logout',{},state.generation); notify(); }
        await call('organizations/remove',{org:org.org});
        await load(false);
      }));
      groups.append(row);
    }
  }
  async function load(initial) {
    state = await call('organizations');
    if (initial) {
      let confirmation;
      try { confirmation = sessionStorage.getItem('space:pending-add'); } catch {}
      if (confirmation) {
        try {
          // Recovery can only reissue a cookie for a committed confirmation.
          await call('organizations/recover',{confirmation});
          state = await call('organizations');
        } catch (e) {
          if (![400,409].includes(e.status)) throw e;
        }
        try { sessionStorage.removeItem('space:pending-add'); } catch {}
      }
    }
    state.organizations.sort((a,b) => Number(b.org === saved('lastOrg')) - Number(a.org === saved('lastOrg')));
    list();
    if (initial && invite) return preview(invite);
    if (initial && state.current && (!targetOrg || state.current === targetOrg) && !new URLSearchParams(location.search).has('manage')) {
      return location.replace(destination(state.current));
    }
    if (!state.current) {
      const choice = targetOrg ? state.organizations.find(org => org.org === targetOrg)
        : state.organizations.length === 1 && state.organizations[0];
      if (choice) pick(choice);
    }
  }
  async function preview(code) {
    const item = await call('organizations/preview',{code});
    input.value = '';
    add.hidden = form.hidden = true;
    const title = document.createElement('strong');
    title.textContent = item.name+' · '+item.org;
    groups.replaceChildren(title,t('addHint'),button(t('add'),async()=>{
      try { sessionStorage.setItem('space:pending-add',item.confirmation); } catch {}
      temp.disabled = true;
      try {
        await call('organizations/confirm',{confirmation:item.confirmation,temporary:temp.checked});
        try { sessionStorage.removeItem('space:pending-add'); } catch {}
      } finally { temp.disabled = false; }
      await load(false);
    }),button(t('cancel'),list));
  }
  add.onsubmit = event => { event.preventDefault(); run(()=>preview(input.value.trim())); };
  run(()=> navigator.locks ? navigator.locks.request('space-organizations',()=>load(true)) : load(true));
  window.addEventListener('storage', event => { if (event.key === 'aithru:login-change') location.reload(); });
}
