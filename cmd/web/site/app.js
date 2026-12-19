'use strict';
const el = id => document.getElementById(id);
el('domain').textContent = location.hostname;
let csrf = '';
function render(session, message = '') {
  csrf = session?.csrfToken || '';
  el('current').textContent = session?.user?.username || '';
  const role = session?.user?.role;
  el('role').textContent = ({superadmin:'超级管理员',admin:'管理员',user:'普通用户'})[role] || role || '';
  el('account').hidden = !session;
  el('signin').hidden = !!session;
  el('pass').value = '';
  el('notice').textContent = message;
}
async function request(action) {
  el('enter').disabled = el('leave').disabled = true;
  el('notice').textContent = '请稍候…';
  const options = {credentials:'same-origin',cache:'no-store',redirect:'error',signal:AbortSignal.timeout(15000)};
  if (action === 'login') {
    options.method = 'POST';
    options.headers = {'Content-Type':'application/json'};
    options.body = JSON.stringify({username:el('name').value.trim(), password:el('pass').value});
  } else if (action === 'logout') {
    options.method = 'POST';
    options.headers = {'X-CSRF-Token':csrf,'Content-Type':'application/json'};
    options.body = '{}';
  }
  try {
    const r = await fetch('/api/v1/auth/' + action,options);
    if (r.status === 401) return render(null, action === 'login' ? '用户名或密码不正确。' : '');
    if (r.status === 429) return render(null,'登录尝试过多，请稍后再试。');
    if (!r.ok) throw new Error();
    if (action === 'logout') return render(null,'已退出登录。');
    const data = await r.json();
    if (!data.user?.username || !data.csrfToken) throw new Error();
    render(data);
  } catch {
    el('notice').textContent = action === 'logout' ? '退出未确认，请刷新后重试。' : '暂时无法连接服务，请稍后重试。';
  } finally {
    el('pass').value = '';
    el('enter').disabled = el('leave').disabled = false;
  }
}
el('login').addEventListener('submit',e => {e.preventDefault(); if (!el('enter').disabled) request('login');});
el('leave').addEventListener('click',() => request('logout'));
request('session');
