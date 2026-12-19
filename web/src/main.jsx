import React, { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './app.css';

const roles = { superadmin: '超级管理员', admin: '管理员', user: '普通用户' };

function App() {
  const [session, setSession] = useState(null);
  const [busy, setBusy] = useState(true);
  const [message, setMessage] = useState('正在检查登录状态…');

  async function request(action, fields) {
    setBusy(true);
    setMessage('请稍候…');
    try {
      const options = { credentials: 'same-origin', cache: 'no-store', redirect: 'error',
        signal: AbortSignal.timeout(15000) };
      if (action !== 'session') {
        options.method = 'POST';
        options.headers = { 'Content-Type': 'application/json' };
        if (action === 'logout') options.headers['X-CSRF-Token'] = session.csrfToken;
        options.body = JSON.stringify(fields || {});
      }
      const result = await fetch('/api/v1/auth/' + action, options);
      if (result.status === 401) {
        setSession(null);
        setMessage(action === 'login' ? '用户名或密码不正确。' : '');
      } else if (result.status === 429) {
        setMessage('请求过于频繁，请稍后再试。');
      } else if (!result.ok) {
        throw new Error();
      } else if (action === 'logout') {
        setSession(null);
        setMessage('已退出登录。');
      } else {
        const { ok, data } = await result.json();
        if (ok !== true || !data?.user?.username || !data.csrfToken) throw new Error();
        setSession(data);
        setMessage('');
      }
    } catch {
      setMessage(action === 'logout' ? '退出未确认，请刷新后重试。' : '暂时无法连接服务，请稍后重试。');
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => { request('session'); }, []);

  function login(event) {
    event.preventDefault();
    if (busy) return;
    const { username, password } = event.currentTarget.elements;
    request('login', { username: username.value.trim(), password: password.value });
    password.value = '';
  }

  return <>
    <aside>
      <div className="brand">
        <svg viewBox="0 0 40 36" aria-hidden="true">
          <path fill="white" d="M0 2h10l14 19-5 7z" />
          <path fill="#7ce6c6" d="M30 2h10L24 23v12H15V22z" />
        </svg>YKGO
      </div>
      <p>管理控制台</p><span id="domain">{location.hostname}</span>
    </aside>
    <section aria-busy={busy}>
      {session ? <div id="account">
        <h1>账号概览</h1><p>已登录管理控制台</p>
        <dl><dt>当前用户</dt><dd>{session.user.username}</dd>
          <dt>账号角色</dt><dd>{roles[session.user.role] || session.user.role}</dd></dl>
        <button disabled={busy} onClick={() => request('logout')}>退出登录</button>
      </div> : <div id="signin">
        <h1>登录管理后台</h1><p>使用安装时创建的管理员账号登录。</p>
        <form id="login" method="post" onSubmit={login}>
          <label>用户名<input id="name" name="username" autoComplete="username" required maxLength={32} placeholder="请输入用户名" /></label>
          <label>密码<input id="pass" name="password" type="password" autoComplete="current-password" required maxLength={128} placeholder="请输入密码" /></label>
          <button id="enter" disabled={busy}>登录 →</button>
        </form>
      </div>}
      <div id="notice" role="status" aria-live="polite">{message}</div>
    </section>
  </>;
}

createRoot(document.getElementById('root')).render(<App />);
