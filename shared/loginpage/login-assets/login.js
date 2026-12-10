import { messages } from './messages.js';

const form = document.querySelector('#login');
const fields = form.elements;
if (fields.org) fields.org.value = new URLSearchParams(location.search).get('org') || '';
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
let requireOrgCode = false;

function renderForm() {
  const t = messages[locale];
  document.querySelector('#login-title').textContent = change.hidden ? t.title : t.changeTitle;
  document.querySelector('#description').textContent = change.hidden ? t.description : t.changeDescription;
  if (change.hidden) {
    submit.textContent = submit.disabled ? t.submitting : t.submit;
  } else {
    submit.textContent = submit.disabled ? t.changeSubmitting : t.changeSubmit;
  }
  error.textContent = serverError || t[errorKey] || '';
}

function renderPreferences() {
  const t = messages[locale];
  document.documentElement.lang = locale;
  document.documentElement.classList.toggle('dark', theme === 'dark' || (theme === 'system' && systemTheme.matches));
  document.title = t.title + ' · Aithru Space';
  document.querySelectorAll('[data-text]').forEach(el => { el.textContent = t[el.dataset.text]; });
  if (fields.org) {
    document.querySelector('label[for=org]').textContent = requireOrgCode ? t.orgCode : t.org;
    fields.org.placeholder = requireOrgCode ? t.orgCodePlaceholder : t.orgPlaceholder;
  }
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

form.addEventListener('submit', async event => {
  event.preventDefault();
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
  submit.disabled = true;
  fields.credentials.disabled = true;
  renderForm();
  try {
    const org = fields.org;
    if (org && change.hidden) {
      const start = await post('/api/auth/start', requireOrgCode ? { Org: org.value } : { OrgName: org.value });
      if (!start.ok) {
        if (start.status === 409) {
          requireOrgCode = true;
          errorKey = 'ambiguousOrg';
          renderPreferences();
          fields.credentials.disabled = false;
          org.focus();
          org.select();
        } else {
          serverError = (await start.text()).trim();
          errorKey = 'failed';
        }
        return;
      }
    }

    const response = await post(form.action, body);
    let code;
    if (org) {
      if (response.status === 204) {
        location.replace('/space/apps');
        return;
      }
      if (response.status === 428) {
        code = 'AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED';
      } else {
        serverError = (await response.text()).trim();
        if (!change.hidden) {
          fields.credentials.hidden = fields.credentials.disabled = false;
          change.hidden = change.disabled = true;
          fields.newPassword.value = fields.confirmPassword.value = '';
        }
      }
    } else {
      const data = await response.json();
      if (response.ok && !data.mfaRequired && data.user?.id && data.currentOrg?.id) {
        location.replace('/space');
        return;
      }
      code = data.mfaRequired ? 'mfa' : data.error?.code;
    }
    if (code === 'AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED') {
      fields.credentials.hidden = fields.credentials.disabled = true;
      change.hidden = change.disabled = false;
      fields.newPassword.focus();
    } else {
      errorKey = Object.hasOwn(messages[locale], code) ? code : 'failed';
    }
  } catch {
    errorKey = 'network';
  } finally {
    fields.credentials.disabled = !change.hidden;
    submit.disabled = false;
    renderForm();
  }
});

systemTheme.addEventListener('change', renderPreferences);
renderPreferences();
