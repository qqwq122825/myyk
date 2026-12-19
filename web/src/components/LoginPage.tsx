import { useState } from 'react';
import { Alert, Button, Form, Input, Spin } from 'antd';
import { LockKeyhole, RefreshCw, ShieldCheck, UserRound } from 'lucide-react';
import { useAuth } from '../auth';
import './login-page.css';

export default function LoginPage() {
  const { loading, error, login, refreshSession } = useAuth();
  const [pending, setPending] = useState(false);
  const [form] = Form.useForm<{ username: string; password: string }>();
  const submit = async ({ username, password }: { username: string; password: string }) => {
    setPending(true);
    try { await login(username, password); }
    catch { /* AuthProvider exposes the safe server error in the alert. */ }
    finally { form.resetFields(['password']); setPending(false); }
  };
  return <main className="console-login" data-login-page>
    <div className="console-login-brand"><span className="console-login-mark" aria-hidden="true"><svg viewBox="0 0 40 40"><path d="M10 29V12l10 9 10-9v17M15 12l5 4 5-4" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round"/></svg></span><b>主通道</b><span>V2</span></div>
    <section className="console-login-card" aria-labelledby="console-login-title">
      <span className="console-login-icon"><ShieldCheck size={27} strokeWidth={1.7}/></span>
      <p className="console-login-kicker">设备管理控制台</p><h1 id="console-login-title">登录控制台</h1>
      <p className="console-login-description">使用服务器账号登录，按已授权范围访问设备与用户。</p>
      {loading ? <div className="console-login-loading" role="status"><Spin/><span>正在验证服务器会话…</span></div> : <>
        {error && <Alert className="console-login-error" type="error" showIcon message="暂时无法登录" description={error}/>}
        <Form form={form} layout="vertical" preserve={false} onFinish={submit} autoComplete="on" requiredMark={false}>
          <Form.Item label="用户名" name="username" rules={[{ required: true, whitespace: true, message: '请输入用户名' }]}><Input size="large" prefix={<UserRound size={17}/>} placeholder="请输入用户名" autoComplete="username" maxLength={32} disabled={pending}/></Form.Item>
          <Form.Item label="密码" name="password" rules={[{ required: true, message: '请输入密码' }]}><Input.Password size="large" prefix={<LockKeyhole size={17}/>} placeholder="请输入密码" autoComplete="current-password" maxLength={128} disabled={pending}/></Form.Item>
          <Button className="console-login-submit" type="primary" htmlType="submit" block size="large" loading={pending}>登录</Button>
        </Form>
        <button className="console-login-retry" onClick={() => void refreshSession()} disabled={pending}><RefreshCw size={13}/>重新检查服务连接</button>
      </>}
      <div className="console-login-security"><LockKeyhole size={14}/><span>使用服务器会话验证身份；应用不将密码写入本地存储。</span></div>
    </section>
    <p className="console-login-initialization">首次使用请先在后端初始化管理员。系统不提供默认密码。</p>
  </main>;
}
