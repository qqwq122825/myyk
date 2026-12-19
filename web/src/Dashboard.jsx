import React, { useEffect, useRef, useState } from 'react';
import './dashboard.css';

const roles = { superadmin:'超级管理员', admin:'管理员', user:'普通用户' };
const paths = {
  phone:'M7 2.5h10a2 2 0 0 1 2 2v15a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2v-15a2 2 0 0 1 2-2ZM12 18h.1',
  users:'M3 21v-2a5 5 0 0 1 5-5h4a5 5 0 0 1 5 5v2M14 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM18 4a4 4 0 0 1 0 7M19 15q3 1 3 6',
  search:'M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0ZM16 16l5 5',
  reload:'M21 4v6h-6M3 20v-6h6M4 9a8.5 8.5 0 0 1 14-3l3 4M20 15a8.5 8.5 0 0 1-14 3l-3-4',
  exit:'M10 3H4v18h6M8 12h13m-5-5 5 5-5 5',
  signal:'M12 12h.1M9 8a5 5 0 0 0 0 8m6-8a5 5 0 0 1 0 8M6 5a10 10 0 0 0 0 14M18 5a10 10 0 0 1 0 14',
  battery:'M3 7h15v10H3ZM21 10v4', close:'M6 6l12 12M6 18 18 6',
  folder:'M3 6a2 2 0 0 1 2-2h5l2 3h8a1 1 0 0 1 1 1v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z'
};
function Icon({name}) {
  return <svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none"
    stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d={paths[name]}/></svg>;
}
const preview = Object.freeze({
  id: 'UI-PREVIEW', remark: 'UI测试设备（非真实设备）', memo: '仅用于点击查看界面',
  brand:'UI测试', model:'界面预览测试机', battery:0, online:false, group:'界面预览'
});
const deviceColumns = ['ID','壁纸','账号','备注','备忘','应用','品牌','版本','APK','地区','网络','电池','在线','分组','安装时间'];
const userColumns = ['用户名','角色','APK ID','设备数量','账号状态','创建时间','有效期'];
const role = u => roles[u.role] || '普通用户';
const date = value => value ? new Date(value).toLocaleDateString('zh-CN') : '—';
function Status({on, labels}) {
  return <span className={'badge '+(on?'green':'')}>{labels[on?0:1]}</span>;
}
function Detail({device:d, close}) {
  const ref = useRef(null);
  useEffect(() => { ref.current.showModal(); }, []);
  const items = [['设备 ID',d.id],['所属账号',d.account],['备注',d.remark],['备忘',d.memo],
    ['品牌',d.brand],['型号',d.model],['分组',d.group],['电量',d.battery==null?'未上报':d.battery+'%'],
    ['连接状态',d.online?'在线':'离线'],['安装时间',date(d.installedAt)]];
  return <dialog ref={ref} aria-labelledby="detail-title" onClose={close}>
    <div className="dialog-title"><h2 id="detail-title">{d.preview?'虚拟设备详情':'设备详情'}</h2>
      <button onClick={()=>ref.current.close()} aria-label="关闭详情"><Icon name="close"/></button></div>
    {d.preview && <p>仅供界面预览，不连接真实设备，不写入数据库。</p>}
    <dl>{items.map(([k,v])=><div key={k}><dt>{k}</dt><dd>{v||'—'}</dd></div>)}</dl>
  </dialog>;
}
function DeviceRow({device:d, open}) {
  return <tr>
    <td><button className="row-link" title={d.id} onClick={()=>open(d)}>{d.id}</button></td>
    <td><span className="phone-tile"><Icon name="phone"/></span></td>
    <td>{d.account}</td><td title={d.remark}>{d.remark || '—'}</td><td title={d.memo}>{d.memo || '—'}</td>
    <td>{d.app || '未上报'}</td><td>{d.brand || '未上报'}<small>{d.model}</small></td>
    {[d.version,d.apk,d.region,d.network].map((v,i)=><td key={i}>{v || '未上报'}</td>)}
    <td><span className={'battery '+(d.battery!=null && d.battery<20?'low':'')}><Icon name="battery"/>
      {d.battery==null?'—':d.battery+'%'}</span></td>
    <td><Status on={d.online} labels={['在线','离线']}/></td>
    <td>{d.group||'—'}</td><td>{date(d.installedAt)}</td></tr>;
}
function UserRow({user:u}) {
  return <tr><td><strong>{u.username}</strong></td><td>{role(u)}</td><td>{u.apkId}</td><td>{u.deviceCount}</td>
    <td><Status on={u.enabled} labels={['启用','停用']}/></td><td>{date(u.createdAt)}</td>
    <td>{u.expiresAt?date(u.expiresAt):'永久有效'}</td></tr>;
}

export default function Dashboard({user,logout,busy,message,expired}) {
  const [devices,setDevices] = useState(true);
  const [query,setQuery] = useState('');
  const [filter,setFilter] = useState('全部');
  const [showPreview,setPreview] = useState(true);
  const [history,setHistory] = useState([]);
  const [size,setSize] = useState(20);
  const [revision,setRevision] = useState(0);
  const [detail,setDetail] = useState(null);
  const [result,setResult] = useState(null);
  const page = history.length + 1;
  const after = history.at(-1);
  const params = new URLSearchParams({limit:String(size)});
  if (after) params.set('after',after);
  const path = devices ? '/api/v1/devices?'+params : '/api/v1/users';
  useEffect(()=>{
    const request = new AbortController();
    (async()=>{
      try {
        const res = await fetch(path,{credentials:'same-origin',cache:'no-store',redirect:'error',
          signal:AbortSignal.any([request.signal,AbortSignal.timeout(15000)])});
        if(request.signal.aborted) return;
        if(res.status===401){ expired(); return; }
        if(!res.ok) throw Error();
        const {ok,data,nextCursor} = await res.json();
        if(!ok || !Array.isArray(data)) throw Error();
        if(!request.signal.aborted) setResult({path,revision,rows:data,next:nextCursor});
      } catch {
        if(!request.signal.aborted) setResult({path,revision,error:true});
      }
    })();
    return ()=>request.abort();
  },[path,revision]);
  const current = result?.path===path && result.revision===revision ? result : null;
  const loaded = current && !current.error;
  const rows = current?.rows || [];
  const virtual = devices && showPreview && page===1 && loaded;
  const source = virtual ? [{...preview,preview:true,account:user.username}, ...rows] : rows;
  const key = query.trim().toLowerCase();
  const visible = source.filter(d=>{
    const fields=devices?[d.id,d.remark,d.account,d.brand,d.model,d.region,d.group]:[d.username,role(d),d.apkId];
    return fields.some(v=>String(v??'').toLowerCase().includes(key)) &&
      (filter==='全部' || (filter==='在线'?d.online:!d.online));
  });
  const list=devices ? visible : visible.slice((page-1)*size,page*size);
  const next=devices?current?.next:page*size<visible.length;
  const columns=devices?deviceColumns:userColumns;
  const refresh=()=>setRevision(r=>r+1);
  function switchTab(value){
    setHistory([]); setDevices(value); setFilter('全部'); setQuery(''); setDetail(null);
  }
  const pageOnly=devices && (page>1 || !!next);
  return <div className="console">
    <header>
      <div className="wordmark"><b>M</b>主通道 <em>V2</em></div>
      <label className="lookup"><Icon name="search"/><input type="search" aria-label="搜索"
        placeholder={devices?(pageOnly?'搜索本页设备 ID / 备注 / 账号':'搜索设备 ID / 备注 / 账号 / 地区…'):'搜索用户名 / 角色 / APK ID'}
        value={query} onChange={e=>{setQuery(e.target.value);if(!devices)setHistory([])}}/></label>
      <div className="metrics">
        {devices && <div className="metric live"><Icon name="signal"/><div><b>{loaded?rows.filter(d=>d.online).length:'—'}</b><small>{pageOnly?'本页在线':'在线设备'}</small></div></div>}
        <div className="metric"><Icon name={devices?'phone':'users'}/><div><b>{loaded?rows.length:'—'}</b><small>{devices?(pageOnly?'本页真实设备':'真实设备'):'用户总数'}</small></div></div>
        {devices && <div className="metric"><span className="demo-dot">D</span><div><b>{virtual?1:0}</b><small>预览设备</small></div></div>}
      </div>
      <div className="profile"><b>{user.username.slice(0,1).toUpperCase()}</b><div>{user.username}<small>{role(user)} · APK {user.apkId}</small></div></div>
      <button disabled={busy} onClick={logout}><Icon name="exit"/>退出</button>
    </header>
    <nav aria-label="工作区">
      <button aria-label="设备列表" aria-pressed={devices} onClick={()=>switchTab(true)}><Icon name="phone"/>设备<span>列表</span></button>
      {['superadmin','admin'].includes(user.role) && <button aria-label="用户列表" aria-pressed={!devices} onClick={()=>switchTab(false)}><Icon name="users"/>用户<span>列表</span></button>}
    </nav>
    <div className="panel">
      <div className="controls">
        <h1>{devices?'设备列表':'用户列表'} <small>{loaded?visible.length:'—'} {devices?'台':'人'}</small></h1>
        <button className="primary" onClick={refresh} disabled={!current}><Icon name="reload"/>刷新状态</button>
        {devices && <>
          <div className="filters">{['全部','在线','离线'].map(s=><button key={s} aria-pressed={filter===s} onClick={()=>setFilter(s)}>{s}</button>)}</div>
          <button className="demo-toggle" aria-pressed={showPreview} onClick={()=>setPreview(!showPreview)}><Icon name="phone"/>显示虚拟设备</button>
        </>}
      </div>
      {message && <div className="warning" role="alert">{message}</div>}
      <div className="scroll" tabIndex={0} aria-busy={!current}>
        <table aria-label={devices?'设备列表':'用户列表'}>
          <thead><tr>{columns.map(c=><th key={c} scope="col">{c}</th>)}</tr></thead>
          <tbody>
            {list.map(d=>devices?<DeviceRow key={d.preview?'preview':'id:'+d.id} device={d} open={setDetail}/>:<UserRow key={d.id} user={d}/>)}
            {!list.length && <tr><td className="empty" colSpan={columns.length}>
              {!current?'正在加载…':current.error?<div role="alert">列表暂时无法加载。<button onClick={refresh}>重试</button></div>:
                key || filter!=='全部'?'没有匹配的记录':devices?'暂无设备':'暂无用户'}
            </td></tr>}
          </tbody>
        </table>
      </div>
      <footer><span>{virtual?'含 1 台虚拟设备，仅供预览':pageOnly?'筛选范围：本页':'已按账号权限显示'}</span>
        <div className="pager">
          <button disabled={!loaded||page===1} onClick={()=>setHistory(h=>h.slice(0,-1))}>上一页</button>
          <b>{page}</b><button disabled={!loaded||!next} onClick={()=>setHistory(h=>[...h,devices?next:null])}>下一页</button>
          <select aria-label="每页条数" value={size} onChange={e=>{setSize(Number(e.target.value));setHistory([])}}>
            {[20,50,100].map(n=><option value={n} key={n}>{n} 条 / 页</option>)}
          </select>
        </div>
      </footer>
    </div>
    {detail && <Detail device={detail} close={()=>setDetail(null)}/>}
  </div>;
}
