import "./theme.js";
import { errorText } from "./error.js";
const one = (selector) => document.querySelector(selector);
const orgPath = (code) => "/admin/orgs/" + encodeURIComponent(code);
const eye = one(".eye");
eye.onclick = () => {
  const input = one("#aPass");
  const show = input.type === "password";
  input.type = show ? "text" : "password";
  eye.classList.toggle("on", show);
  eye.setAttribute("aria-label", show ? "隐藏密码" : "显示密码");
};
one("#adminLoginForm").onsubmit = async (event) => {
  event.preventDefault();
  const submit = one("#aSubmit"),
    error = one("#aErr");
  submit.disabled = true;
  error.hidden = true;
  try {
    const response = await fetch("/api/admin/login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(Object.fromEntries(new FormData(event.target))),
    });
    if (!response.ok)
      throw new Error(await errorText(response) || "登录失败");
    const org = new URLSearchParams(location.search).get("org") || "";
    location.replace(
      /^[a-z0-9][a-z0-9_-]{0,62}$/.test(org) ? orgPath(org) : "/admin/",
    );
  } catch (e) {
    error.hidden = false;
    error.textContent = e.message;
    submit.disabled = false;
  }
};
