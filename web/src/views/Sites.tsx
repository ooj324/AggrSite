import { useCallback, useEffect, useState } from 'react';
import { api } from '../api';
import type { Site } from '../api';
import { Activity, Check, ExternalLink, Globe2, Layers3, Plus, ShieldCheck, Trash2, Wallet, X } from 'lucide-react';
import { EmptyState, PageHeader, SearchInput, StatusBadge, SummaryStrip, TableSkeleton } from '../components/ui';
import { Modal } from '../components/Modal';
import { useAlert } from '../components/AlertProvider';

const guessPlatformFromUrl = (url: string) => {
  const lowerUrl = url.toLowerCase();
  const compactUrl = lowerUrl.replace(/[-_\s]/g, '');
  if (compactUrl.includes('agentrouter')) return 'agentrouter';
  if (compactUrl.includes('sub2api') || compactUrl.includes('aiproxy')) return 'sub2api';
  if (compactUrl.includes('oneapi')) return 'one-api';
  if (compactUrl.includes('tabitoken') || compactUrl.includes('quantumnous')) return 'new-api-v1';
  if (lowerUrl.includes('api.openai.com') || compactUrl.includes('newapi')) return 'new-api';
  return '';
};

export default function Sites() {
  const { showAlert } = useAlert();
  const [searchQuery, setSearchQuery] = useState('');
  const [filterPlatform, setFilterPlatform] = useState('all');
  const [sites, setSites] = useState<Site[]>([]);
  const [loading, setLoading] = useState(true);
  const [showModal, setShowModal] = useState(false);
  const [editingSite, setEditingSite] = useState<Site | null>(null);
  const [platforms, setPlatforms] = useState<string[]>([]);
  const [selectedIds, setSelectedIds] = useState<number[]>([]);
  const [batchLoading, setBatchLoading] = useState(false);
  const [pinging, setPinging] = useState<number | null>(null);
  const [sortBy, setSortBy] = useState<'custom' | 'balance'>('custom');

  const loadData = useCallback(async () => {
    try {
      const [siteResults, platformResults] = await Promise.all([api.get('/api/sites'), api.get('/api/platforms')]);
      setSites((siteResults as unknown as Site[]) || []);
      setPlatforms((platformResults as unknown as string[]) || []);
    } catch (error) {
      showAlert(`加载失败：${error}`);
    } finally {
      setLoading(false);
    }
  }, [showAlert]);
  useEffect(() => { void loadData(); }, [loadData]);

  const filteredSites = sites.filter(site => {
    if (filterPlatform !== 'all' && site.platform !== filterPlatform) return false;
    const search = searchQuery.trim().toLowerCase();
    return !search || [site.name, site.url, site.platform].some(value => value.toLowerCase().includes(search));
  }).sort((left, right) => sortBy === 'balance'
    ? (right.total_balance || 0) - (left.total_balance || 0)
    : (left.sort_order || 0) - (right.sort_order || 0) || left.id - right.id);

  const openEdit = (site?: Site) => { setEditingSite(site || null); setShowModal(true); };
  const handleDelete = async (id: number) => {
    if (!window.confirm('您确定要删除此站点吗？关联账户也会被一并删除。')) return;
    try {
      await api.delete(`/api/sites/${id}`);
      setSelectedIds(previous => previous.filter(selected => selected !== id));
      await loadData();
    } catch (error) { showAlert(`删除失败：${error}`); }
  };
  const handleToggleStatus = async (site: Site) => {
    const status = site.status === 'active' ? 'disabled' : 'active';
    if (status === 'disabled' && !window.confirm(`确定要禁用站点「${site.name}」吗？其关联账户将暂时归档。`)) return;
    try { await api.put(`/api/sites/${site.id}`, { status }); await loadData(); }
    catch (error) { showAlert(`状态更新失败：${error}`); }
  };
  const handleBatchAction = async (action: string) => {
    if (!selectedIds.length) return;
    if (['delete', 'disable'].includes(action) && !window.confirm(action === 'delete'
      ? `确定删除选中的 ${selectedIds.length} 个站点及其关联账户吗？`
      : `确定禁用选中的 ${selectedIds.length} 个站点吗？关联账户将被暂时归档。`)) return;
    setBatchLoading(true);
    try {
      const response = await api.post('/api/sites/batch', { ids: selectedIds, action }) as any;
      if (response?.failedItems?.length) showAlert(`部分站点操作失败：\n${response.failedItems.map((item: any) => `${item.id}: ${item.message}`).join('\n')}`);
      else showAlert(`已完成对 ${selectedIds.length} 个站点的操作。`);
      setSelectedIds([]);
      await loadData();
    } catch (error) { showAlert(`批量操作失败：${error}`); }
    finally { setBatchLoading(false); }
  };
  const handlePing = async (site: Site) => {
    setPinging(site.id);
    try {
      const result = await api.post('/api/sites/ping', { url: site.url }) as any;
      showAlert(`站点连通正常 · ${result.latency_ms} ms · HTTP ${result.status_code}`);
    } catch (error) { showAlert(`连通测试失败：${error}`); }
    finally { setPinging(null); }
  };

  const siteBalance = sites.reduce((total, site) => total + (site.total_balance || 0), 0);
  const selectedAll = filteredSites.length > 0 && filteredSites.every(site => selectedIds.includes(site.id));
  const clearFilters = () => { setSearchQuery(''); setFilterPlatform('all'); setSelectedIds([]); };

  return (
    <div className="animate-fade-in">
      <PageHeader eyebrow="CONNECTED PLATFORMS" title="站点管理" description="把分散的平台连接起来，让每一笔余额都有归处。" actions={<button onClick={() => openEdit()} className="btn btn-primary"><Plus size={15} />添加站点</button>} />
      <SummaryStrip items={[
        { label: '已接入站点', value: loading ? '—' : sites.length, icon: Globe2 },
        { label: '已启用', value: loading ? '—' : sites.filter(site => site.status === 'active').length, icon: ShieldCheck, tone: 'tone-success' },
        { label: '平台类型', value: loading ? '—' : new Set(sites.map(site => site.platform)).size, icon: Layers3, tone: 'tone-info' },
        { label: '站点总余额', value: loading ? '—' : `$${siteBalance.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`, icon: Wallet, tone: 'tone-warning' },
      ]} />
      <div className="table-toolbar">
        <div className="toolbar-filters">
          <SearchInput value={searchQuery} onChange={value => { setSearchQuery(value); setSelectedIds([]); }} placeholder="搜索站点名称、地址或平台…" label="搜索站点" />
          <select className="filter-select" aria-label="筛选平台" value={filterPlatform} onChange={event => { setFilterPlatform(event.target.value); setSelectedIds([]); }}><option value="all">所有平台</option>{platforms.map(platform => <option key={platform} value={platform}>{platform}</option>)}</select>
        </div>
        <div className="segmented-control" role="group" aria-label="站点排序">
          <button type="button" className={sortBy === 'custom' ? 'is-active' : ''} aria-pressed={sortBy === 'custom'} onClick={() => setSortBy('custom')}>默认排序</button>
          <button type="button" className={sortBy === 'balance' ? 'is-active' : ''} aria-pressed={sortBy === 'balance'} onClick={() => setSortBy('balance')}>按余额排序</button>
        </div>
      </div>
      {selectedIds.length > 0 && <div className="batch-bar">
        <span className="flex items-center gap-2 font-semibold">已选择 {selectedIds.length} 个站点<button type="button" onClick={() => setSelectedIds([])} aria-label="清除站点选择" className="ml-1 rounded p-1 hover:bg-primary/10"><X size={14} /></button></span>
        <div className="batch-actions">
          {[["enable", '启用'], ["disable", '禁用'], ["enableSystemProxy", '开系统代理'], ["disableSystemProxy", '关系统代理']].map(([action, label]) => <button key={action} type="button" disabled={batchLoading} onClick={() => void handleBatchAction(action)} className="btn btn-secondary btn-sm">{label}</button>)}
          <button type="button" disabled={batchLoading} onClick={() => void handleBatchAction('delete')} className="btn btn-danger btn-sm"><Trash2 size={13} />删除</button>
        </div>
      </div>}
      <section className="panel" aria-label="站点列表">
        {loading ? <TableSkeleton columns={8} /> : <>
          {filteredSites.length > 0 ? <div className="overflow-x-auto"><table className="data-table min-w-[1080px]" aria-label="已连接的 API 站点">
            <thead><tr>
              <th className="w-10 text-center"><input type="checkbox" aria-label="选择当前筛选中的所有站点" checked={selectedAll} onChange={event => setSelectedIds(event.target.checked ? filteredSites.map(site => site.id) : [])} /></th>
              <th>站点 / 地址</th><th>签到页面</th><th>可用余额</th><th>状态</th><th>代理与权重</th><th>平台</th><th>创建时间</th><th className="text-center w-28">操作</th>
            </tr></thead>
            <tbody>{filteredSites.map(site => <tr key={site.id} className={selectedIds.includes(site.id) ? '!bg-primary/5' : ''}>
              <td className="text-center"><input type="checkbox" aria-label={`选择站点 ${site.name}`} checked={selectedIds.includes(site.id)} onChange={event => setSelectedIds(previous => event.target.checked ? [...new Set([...previous, site.id])] : previous.filter(id => id !== site.id))} /></td>
              <td><div className="site-identity"><span className={`site-avatar variant-${site.id % 5}`}>{site.name.slice(0, 1)}</span><div><a href={site.url} target="_blank" rel="noopener noreferrer" className="site-name inline-flex items-center gap-1.5 hover:text-primary">{site.name}<ExternalLink size={10} className="text-textMuted" /></a><div className="site-domain" title={site.url}>{site.url.replace(/^https?:\/\//, '')}</div></div></div></td>
              <td><a className="inline-flex max-w-40 items-center gap-1.5 rounded-md px-2 py-1 text-[11px] text-textSecondary hover:bg-primary/10 hover:text-primary" href={site.external_checkin_url || site.url} target="_blank" rel="noopener noreferrer" title={site.external_checkin_url || site.url}><span className="max-w-[125px] truncate">{site.external_checkin_url ? '自定义签到页' : '平台首页'}</span><ExternalLink size={10} /></a></td>
              <td className="money whitespace-nowrap text-[13px] font-semibold">${(site.total_balance || 0).toFixed(2)}</td>
              <td><button type="button" className="text-left" onClick={() => void handleToggleStatus(site)} title="点击切换状态" aria-label={`切换站点 ${site.name} 状态`}><StatusBadge tone={site.status === 'active' ? 'success' : 'neutral'}>{site.status === 'active' ? '已启用' : '已禁用'}</StatusBadge></button></td>
              <td><div className="flex flex-col gap-1.5"><StatusBadge tone={site.use_system_proxy || site.proxy_url ? 'primary' : 'neutral'}>{site.use_system_proxy ? '系统代理' : site.proxy_url ? '独立代理' : '直连'}</StatusBadge><span className="text-[10px] text-textMuted">权重 {site.sort_order || 0}</span></div></td>
              <td><StatusBadge tone="neutral" dot={false}>{site.platform}</StatusBadge></td>
              <td className="whitespace-nowrap text-[11px] text-textSecondary">{site.created_at ? new Date(site.created_at).toLocaleDateString() : '—'}</td>
              <td><div className="flex items-center justify-center gap-1.5"><button type="button" disabled={pinging === site.id} onClick={() => void handlePing(site)} className="icon-button !h-8 !w-8 hover:!text-info" title="测试站点连通性" aria-label={`测试 ${site.name} 连通性`}>{pinging === site.id ? <span className="button-spinner" /> : <Activity size={15} />}</button><button type="button" onClick={() => openEdit(site)} className="icon-button !h-8 !w-8 hover:!text-primary" title="编辑站点" aria-label={`编辑 ${site.name}`}><Layers3 size={15} /></button><button type="button" onClick={() => void handleDelete(site.id)} className="icon-button !h-8 !w-8 hover:!text-danger" title="删除站点" aria-label={`删除 ${site.name}`}><Trash2 size={15} /></button></div></td>
            </tr>)}</tbody>
          </table></div> : <EmptyState icon={Globe2} title={sites.length ? '没有匹配的站点' : '连接您的第一个站点'} description={sites.length ? '尝试其他关键词或平台筛选条件。' : '添加 API 平台，开始集中管理账户与余额。'} action={<button type="button" className={`btn ${sites.length ? 'btn-secondary' : 'btn-primary'} btn-sm`} onClick={() => { if (sites.length) clearFilters(); else openEdit(); }}><Plus size={14} />{sites.length ? '清除筛选' : '添加站点'}</button>} />}
        </>}
        <div className="table-footer"><span>显示 {filteredSites.length} 个站点，共 {sites.length} 个</span><span className="flex items-center gap-1.5"><Check size={12} />管理平台连接与网络配置</span></div>
      </section>
      {showModal && <SiteModal site={editingSite} platforms={platforms} onClose={() => setShowModal(false)} onSaved={() => { setShowModal(false); void loadData(); }} />}
    </div>
  );
}

function SiteModal({ site, platforms, onClose, onSaved }: any) {
  const { showAlert } = useAlert();
  const [formData, setFormData] = useState({
    name: site?.name || '', url: site?.url || '', platform: site?.platform || platforms[0] || 'new-api',
    status: site?.status || 'active', proxy_url: site?.proxy_url || '', use_system_proxy: site?.use_system_proxy || false,
    external_checkin_url: site?.external_checkin_url || '', external_checkin_method: site?.external_checkin_method || '',
    external_checkin_auth_header: site?.external_checkin_auth_header || '', external_checkin_auth_prefix: site?.external_checkin_auth_prefix ?? '',
    custom_headers: site?.custom_headers || '', turnstile_site_key: site?.turnstile_site_key || '',
  });
  const [useAdvancedCheckin, setUseAdvancedCheckin] = useState(!!site?.external_checkin_method || !!site?.external_checkin_auth_header);
  const [advCheckin, setAdvCheckin] = useState({ method: site?.external_checkin_method || 'POST', url: site?.external_checkin_url || '', auth_header: site?.external_checkin_auth_header ?? 'Authorization', auth_prefix: site?.external_checkin_auth_prefix ?? 'Bearer ', body: site?.external_checkin_body ?? '' });
  useEffect(() => {
    if (!site?.external_checkin_url || site?.external_checkin_method) return;
    const value = site.external_checkin_url.trim();
    if (value.startsWith('{')) {
      try { const parsed = JSON.parse(value); setAdvCheckin(previous => ({ ...previous, ...parsed })); setUseAdvancedCheckin(true); }
      catch { /* Preserve legacy malformed value for user correction. */ }
    } else if (value.includes('|')) {
      const [method, ...url] = value.split('|');
      setAdvCheckin(previous => ({ ...previous, method: method.toUpperCase(), url: url.join('|') }));
      setUseAdvancedCheckin(true);
    }
  }, [site]);
  const [loading, setLoading] = useState(false);
  const [detecting, setDetecting] = useState(false);
  const [pinging, setPinging] = useState(false);
  const inputClass = 'w-full rounded-lg border border-border bg-background px-3 py-2.5 text-[12px] text-textPrimary outline-none transition-colors focus:border-primary';
  const labelClass = 'field-label mb-1.5 block';
  const updateField = (field: string, value: unknown) => setFormData(previous => ({ ...previous, [field]: value }));

  const handleDetect = async () => {
    if (!formData.url.trim()) { showAlert('请先输入站点 URL。'); return; }
    setDetecting(true);
    try { const result = await api.post('/api/sites/detect', { url: formData.url }) as any; setFormData(previous => ({ ...previous, platform: result.platform, url: result.url || previous.url })); showAlert(`已识别平台：${result.platform}`); }
    catch (error) { showAlert(`平台识别失败：${error}`); }
    finally { setDetecting(false); }
  };
  const handlePing = async () => {
    if (!formData.url.trim()) { showAlert('请先输入站点 URL。'); return; }
    setPinging(true);
    try { const result = await api.post('/api/sites/ping', { url: formData.url }) as any; showAlert(`站点连通正常 · ${result.latency_ms} ms · HTTP ${result.status_code}`); }
    catch (error) { showAlert(`连通测试失败：${error}`); }
    finally { setPinging(false); }
  };
  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    const payload: Record<string, unknown> = { ...formData };
    if (useAdvancedCheckin) {
      if (!advCheckin.url.trim()) { showAlert('请填写高级签到接口的目标 URL。'); return; }
      const body = advCheckin.body.trim();
      if (body && body.toLowerCase() !== 'none') {
        try { JSON.parse(body); } catch { showAlert('签到请求体必须是有效的 JSON，或填写 none。'); return; }
      }
      Object.assign(payload, { external_checkin_url: advCheckin.url.trim(), external_checkin_method: advCheckin.method, external_checkin_auth_header: advCheckin.auth_header, external_checkin_auth_prefix: advCheckin.auth_prefix, external_checkin_body: advCheckin.body });
    } else Object.assign(payload, { external_checkin_method: '', external_checkin_auth_header: '', external_checkin_auth_prefix: '', external_checkin_body: '' });
    if (formData.custom_headers.trim()) {
      try { JSON.parse(formData.custom_headers); } catch { showAlert('自定义 Header 必须是有效的 JSON。'); return; }
    } else payload.custom_headers = '{}';
    setLoading(true);
    try { if (site) await api.put(`/api/sites/${site.id}`, payload); else await api.post('/api/sites', payload); onSaved(); }
    catch (error) { showAlert(`保存失败：${error}`); }
    finally { setLoading(false); }
  };

  return <Modal title={site ? '编辑站点' : '添加站点'} onClose={onClose}>
    <form id="site-form" className="flex flex-col gap-5 p-5 sm:p-6" onSubmit={event => void handleSubmit(event)}>
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <label><span className={labelClass}>站点名称</span><input required maxLength={100} autoComplete="organization" className={inputClass} value={formData.name} onChange={event => updateField('name', event.target.value)} placeholder="例如：我的 API 服务" /></label>
        <label><span className={labelClass}>平台类型</span><select required className={inputClass} value={formData.platform} onChange={event => updateField('platform', event.target.value)}><option value="" disabled>选择平台类型</option>{platforms.map((platform: string) => <option key={platform} value={platform}>{platform}</option>)}</select></label>
        <div className="sm:col-span-2"><label htmlFor="site-url" className={labelClass}>站点 URL</label><div className="flex flex-wrap gap-2"><input id="site-url" required type="url" className={`${inputClass} min-w-[180px] flex-1`} value={formData.url} onChange={event => { const url = event.target.value; updateField('url', url); const platform = guessPlatformFromUrl(url); if (platform) updateField('platform', platform); }} placeholder="https://api.example.com" /><button type="button" onClick={() => void handleDetect()} disabled={detecting} className="btn btn-secondary btn-sm">{detecting ? <span className="button-spinner" /> : <Layers3 size={13} />}{detecting ? '识别中' : '自动识别'}</button><button type="button" onClick={() => void handlePing()} disabled={pinging} className="btn btn-secondary btn-sm">{pinging ? <span className="button-spinner" /> : <Activity size={13} />}{pinging ? '测试中' : '测试连通'}</button></div></div>
        <label><span className={labelClass}>连接状态</span><select className={inputClass} value={formData.status} onChange={event => updateField('status', event.target.value)}><option value="active">已启用</option><option value="disabled">已禁用</option></select></label>
        <label><span className={labelClass}>独立代理 URL</span><input type="url" className={inputClass} value={formData.proxy_url} onChange={event => updateField('proxy_url', event.target.value)} placeholder="可选，如 http://127.0.0.1:7890" /></label>
        {!useAdvancedCheckin && <label className="sm:col-span-2"><span className={labelClass}>自定义签到页面 URL <span className="font-normal text-textMuted">可选</span></span><input type="url" className={inputClass} value={formData.external_checkin_url} onChange={event => updateField('external_checkin_url', event.target.value)} placeholder="默认使用站点主页" /></label>}
        <label className="sm:col-span-2"><span className={labelClass}>Cloudflare Turnstile Site Key <span className="font-normal text-textMuted">可选</span></span><input className={inputClass} value={formData.turnstile_site_key} onChange={event => updateField('turnstile_site_key', event.target.value)} placeholder="站点需要验证码时填写" /></label>
      </div>
      <label className="flex cursor-pointer items-start gap-2.5 rounded-lg border border-border bg-background p-3"><input type="checkbox" checked={useAdvancedCheckin} onChange={event => { setUseAdvancedCheckin(event.target.checked); if (event.target.checked && !advCheckin.url) setAdvCheckin(previous => ({ ...previous, url: formData.external_checkin_url || formData.url })); }} /><span className="text-[12px] font-medium">配置高级签到请求<span className="mt-1 block text-[10px] font-normal leading-relaxed text-textMuted">自定义 HTTP 方法、认证请求头和请求体。</span></span></label>
      {useAdvancedCheckin && <section className="flex flex-col gap-4 rounded-lg border border-border bg-background p-4" aria-label="高级签到配置">
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-[105px_1fr]"><label><span className={labelClass}>请求方法</span><select className={inputClass} value={advCheckin.method} onChange={event => setAdvCheckin(previous => ({ ...previous, method: event.target.value }))}>{['POST', 'GET', 'PUT', 'PATCH'].map(method => <option key={method}>{method}</option>)}</select></label><label><span className={labelClass}>签到目标 URL</span><input required type="url" className={inputClass} value={advCheckin.url} onChange={event => setAdvCheckin(previous => ({ ...previous, url: event.target.value }))} placeholder="https://api.example.com/api/user/checkin" /></label></div>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2"><label><span className={labelClass}>认证 Header 名称</span><input className={inputClass} value={advCheckin.auth_header} onChange={event => setAdvCheckin(previous => ({ ...previous, auth_header: event.target.value }))} placeholder="Authorization（none 禁用）" /></label><label><span className={labelClass}>认证前缀</span><input className={inputClass} value={advCheckin.auth_prefix} onChange={event => setAdvCheckin(previous => ({ ...previous, auth_prefix: event.target.value }))} placeholder="Bearer " /></label></div>
        <p className="m-0 text-[10px] leading-relaxed text-textMuted">请求认证信息将使用关联账户的签到凭据。 POST / PUT / PATCH 可填写 JSON 请求体；填写 <code>none</code> 表示不发送请求体。</p>
        <label><span className={labelClass}>请求体 JSON <span className="font-normal text-textMuted">可选</span></span><textarea rows={3} className={`${inputClass} resize-y font-mono`} value={advCheckin.body} onChange={event => setAdvCheckin(previous => ({ ...previous, body: event.target.value }))} placeholder={'留空默认使用 {}\nnone 表示空请求体'} /></label>
      </section>}
      <label><span className={labelClass}>自定义 HTTP Headers <span className="font-normal text-textMuted">JSON，可选</span></span><textarea rows={3} className={`${inputClass} resize-y font-mono`} value={formData.custom_headers} onChange={event => updateField('custom_headers', event.target.value)} placeholder={'{"X-My-Header": "value"}'} /></label>
      <label className="flex cursor-pointer items-center gap-2.5 text-[12px]"><input type="checkbox" checked={formData.use_system_proxy} onChange={event => updateField('use_system_proxy', event.target.checked)} /><span>为此站点使用系统代理</span></label>
    </form>
    <div className="modal-footer"><button type="button" onClick={onClose} className="btn btn-secondary">取消</button><button type="submit" form="site-form" disabled={loading} className="btn btn-primary">{loading ? <><span className="button-spinner" />保存中…</> : <><Check size={14} />保存站点</>}</button></div>
  </Modal>;
}
