import React, { useState } from 'react';
import type { FormEvent } from 'react';
import './performance-page.css';

const sections = [
  {
    title: '列表范围（影响最大）',
    options: [
      { label: '不加载离线设备', hint: '打开后只显示在线设备。关闭后也显示历史离线设备，数量多时列表可能变慢。' },
      { label: '不预加载下一页', hint: '只加载当前页的内容，翻页时再加载下一页。' },
    ],
  },
  {
    title: '设备详情',
    options: [
      { label: '不加载状态详情', hint: '省略电量、网络、品牌等详细信息，列表中的对应列会留空。' },
      { label: '不加载缩略图', hint: '用统一的图标替代列表中的图片，减少图片加载。', defaultOn: true },
    ],
  },
  {
    title: '附加查询',
    options: [
      { label: '不统计分组数量', hint: '保留分组名称，不显示每个分组的设备数。' },
      { label: '不加载统计摘要', hint: '省略今日和昨日的统计信息，保留列表本身。' },
    ],
  },
];

const options = sections.flatMap(section => section.options);
const all = options.map(option => option.label);
const defaults = options.filter(option => option.defaultOn).map(option => option.label);

// Isolated design preview. No account, device query or persistent storage is involved.
export default function PerformancePage() {
  const [enabled, setEnabled] = useState(defaults);
  const [limit, setLimit] = useState('0');
  const [feedback, setFeedback] = useState<'editing' | 'invalid' | 'saved'>('editing');

  function toggle(label: string) {
    setEnabled(current => current.includes(label)
      ? current.filter(item => item !== label)
      : [...current, label]);
  }

  function reset(next: string[]) {
    setEnabled(next);
    setLimit('0');
    setFeedback('editing');
  }

  function previewLimit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!/^\d+$/.test(limit) || !Number.isSafeInteger(Number(limit))) {
      setFeedback('invalid');
      return;
    }
    setLimit(String(Number(limit)));
    setFeedback('saved');
  }

  return (
    <section className="content-page performance-page" aria-labelledby="performance-title">
      <div className="performance-body">
        <header>
          <h1 id="performance-title">性能 <span>仅预览</span></h1>
          <p>超级管理员、普通管理员和普通用户看到相同的配置项。打开开关可精简列表，关闭则显示更多信息。<br/>
            当前设置仅在本页预览，不会改变服务器返回的数据，离开页面后重置。</p>
        </header>

        <div className="performance-card performance-presets" role="group" aria-label="列表预设">
          <button type="button" className="performance-primary" onClick={() => setEnabled(all)}>最快（全开）</button>
          <button type="button" onClick={() => reset(defaults)}>恢复默认</button>
          <button type="button" className="performance-full" onClick={() => reset([])}>完整列表（可能很慢）</button>
          <span role="status">已开启 {enabled.length} / {all.length} 项</span>
        </div>

        {sections.map(({ title, options }) => (
          <section className="performance-group" key={title}>
            <h2>{title}</h2>
            {options.map(({ label, hint }) => (
              <button type="button" className="performance-card performance-option" key={label}
                role="switch" aria-checked={enabled.includes(label)}
                aria-label={label} aria-describedby={`hint-${label}`} onClick={() => toggle(label)}>
                <span>
                  <strong>{label}</strong>
                  <span className="performance-hint" id={`hint-${label}`}>{hint}</span>
                </span>
                <span className="performance-track" aria-hidden="true"/>
              </button>
            ))}
          </section>
        ))}

        <section className="performance-group">
          <h2>数量上限</h2>
          <form className="performance-card performance-limit" onSubmit={previewLimit}>
            <label htmlFor="performance-count">最多返回多少台</label>
            <p className="performance-hint" id="performance-limit-help">0 表示不限制。例如填 2000，列表最多显示 2000 台。</p>
            <div className="performance-input">
              <input id="performance-count" inputMode="numeric" autoComplete="off" value={limit}
                aria-invalid={feedback === 'invalid'} aria-describedby="performance-limit-help performance-result"
                onChange={event => { setLimit(event.target.value); setFeedback('editing'); }}/>
              <button type="submit" className="performance-primary">保存上限</button>
            </div>
            <p id="performance-result" className="performance-feedback" role="status">
              {feedback === 'invalid' && '请输入有效的非负整数，0 表示不限制。'}
              {feedback === 'saved' && `仅在本页预览：${limit === '0' ? '不限制数量' : `最多 ${limit} 台`}，未提交到服务器。`}
            </p>
          </form>
        </section>
      </div>
    </section>
  );
}
