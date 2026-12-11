import { useEffect, useRef, useState } from 'react';
import { api } from '../api';
import type { Account, Site } from '../api';
import { Plus, Edit2, Trash2, CalendarCheck, Link as LinkIcon, RefreshCw, Key, ChevronUp, ChevronDown, List } from 'lucide-react';
import AccountDetails from './AccountDetails';
import { Modal } from '../components/Modal';
import { format } from 'date-fns';
import { useAlert } from '../components/AlertProvider';

const parseAccountExtraConfig = (account: any): Record<string, any> => {
  try {
    return JSON.parse(account?.extra_config || "{}") || {};
  } catch {
    return {};
  }
};

const resolveAccountCredentialMode = (account: any): 'session' | 'apikey' => {
  const cfg = parseAccountExtraConfig(account);
  if (cfg.credentialMode === 'apikey') return 'apikey';
  if (cfg.credentialMode === 'session') return 'session';
  if (account?.api_token) return 'apikey';
  if (typeof account?.access_token === 'string' && account.access_token.trim()) return 'session';
  return 'apikey';
};

const isCookieBased = (account: any) => {
  // Sub2API uses a JWT access token plus a rotating refresh token. Its JWT is
  // often longer than 80 characters, so the generic cookie-length heuristic
  // would incorrectly label password-logged-in accounts as Cookie.
  if (String(account?.site_platform || '').trim().toLowerCase() === 'sub2api') return false;

  const cfg = parseAccountExtraConfig(account);
  if (cfg.newApiV1Auth?.refreshCookie) return true;
  
  const token = typeof account?.access_token === 'string' ? account.access_token.trim() : '';
  if (!token) return false;
  
  if (token.toLowerCase().includes('session=')) return true;
  if (token.includes(';')) return true;
  
  // 根据实际使用情况，访问令牌 (PAT) 的长度通常不超过 32 个字符。
  // 如果符合这个长度限制，并且等号（如果有）只出现在末尾，那就是访问令牌，不是 Cookie。
  if (token.length < 33) {
    const eqIdx = token.indexOf('=');
    if (eqIdx < 0 || token.substring(eqIdx).replace(/=/g, '') === '') {
      return false;
    }
  }
  
  const eqIdx = token.indexOf('=');
  if (eqIdx > 0 && token.substring(eqIdx).replace(/=/g, '') !== '') return true;
  
  if (token.length >= 80) return true;
  
  return false;
};

const getErrorPayload = (err: any): any => err?.data || err?.response?.data || null;

const getErrorMessage = (err: any): string => {
  const payload = getErrorPayload(err);
  if (payload?.message) return String(payload.message);
  if (err?.message) return String(err.message);
  return String(err || 'Unknown error');
};

const isShieldBlockedMessage = (message: string) => {
  const text = message.toLowerCase();
  return text.includes('shield') ||
    text.includes('cloudflare') ||
    text.includes('challenge') ||
    text.includes('acw_sc__v2') ||
    text.includes('cdn_sec_tc') ||
    text.includes('var arg1') ||
    text.includes('反爬') ||
    text.includes('人机验证');
};

export default function Accounts() {
  const { showAlert } = useAlert();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [sites, setSites] = useState<Site[]>([]);
  const [loading, setLoading] = useState(true);
  const [showModal, setShowModal] = useState(false);
  const [detailAccount, setDetailAccount] = useState<Account | null>(null);
  const [editingAccount, setEditingAccount] = useState<Account | null>(null);
  const [rebindMode, setRebindMode] = useState(false);
  const [actionLoading, setActionLoading] = useState<{ id: number; type: 'checkin' | 'refresh' | 'toggle-checkin' | 'generate-token' } | null>(null);

  // Selection & Batch
  const [selectedIds, setSelectedIds] = useState<number[]>([]);
  const [batchLoading, setBatchLoading] = useState(false);

  // Filters & Sorting
  const [filterSiteId, setFilterSiteId] = useState<string>('all');
  const [filterStatus, setFilterStatus] = useState<string>('active_only');
  const [searchQuery, setSearchQuery] = useState<string>('');
  const [sortField, setSortField] = useState<string>('id');
  const [sortDirection, setSortDirection] = useState<'asc' | 'desc'>('asc');

  const loadData = async () => {
    try {
      // include_archived=true so the 已归档 filter can show them; the status
      // filter hides archived rows by default.
      const [accRes, sitesRes] = await Promise.all([
        api.get('/api/accounts?include_archived=true'),
        api.get('/api/sites')
      ]);
      setAccounts((accRes as any) || []);
      setSites((sitesRes as any) || []);
    } catch (err: any) {
      console.error(err);
      showAlert(`加载失败: ${err}`);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  const handleDelete = async (id: number) => {
    if (!confirm('确定要删除此账户吗？')) return;
    try {
      await api.delete(`/api/accounts/${id}`);
      setSelectedIds(selectedIds.filter(x => x !== id));
      loadData();
    } catch (err: any) {
      showAlert(`错误: ${err}`);
    }
  };

  const handleBatchAction = async (action: string) => {
    if (selectedIds.length === 0) return;
    if (action === 'delete') {
      if (!confirm(`确定要删除选中的 ${selectedIds.length} 个账号吗？`)) return;
    }
    if (action === 'generate-token') {
      if (!confirm(`换取后将为选中的账号生成长效访问令牌 (PAT) 并替换掉 Cookie。是否继续？`)) return;
    }

    setBatchLoading(true);
    try {
      if (['checkin', 'refresh', 'generate-token'].includes(action)) {
         let failedItems = [];
         let successCount = 0;
         for (const id of selectedIds) {
           try {
              if (action === 'checkin') await api.post(`/api/checkin/${id}`);
              if (action === 'refresh') await api.post(`/api/balance/refresh/${id}`);
              if (action === 'generate-token') await api.post(`/api/accounts/${id}/generate-access-token`);
              successCount++;
           } catch (e: any) {
              failedItems.push({ id, message: e.message || e.toString() });
           }
         }
         if (failedItems.length > 0) {
           showAlert(`成功 ${successCount} 个，失败 ${failedItems.length} 个:\n` + failedItems.map((f: any) => `ID ${f.id}: ${f.message}`).join('\n'));
         } else {
           showAlert(`成功操作 ${successCount} 个账号`);
         }
      } else {
        const res = await api.post('/api/accounts/batch', { ids: selectedIds, action });
        const data = res as any;
        if (data.failedItems && data.failedItems.length > 0) {
          showAlert(`部分操作失败:\n` + data.failedItems.map((f: any) => `ID ${f.id}: ${f.message}`).join('\n'));
        }
      }
      setSelectedIds([]);
      loadData();
    } catch (err: any) {
      showAlert(`错误: ${err}`);
    } finally {
      setBatchLoading(false);
    }
  };

  const toggleSelectAll = (checked: boolean) => {
    if (checked) {
      setSelectedIds(filteredAccounts.map(s => s.id));
    } else {
      setSelectedIds([]);
    }
  };

  const toggleSelect = (id: number, checked: boolean) => {
    if (checked) {
      setSelectedIds([...selectedIds, id]);
    } else {
      setSelectedIds(selectedIds.filter(x => x !== id));
    }
  };

  const handleAction = async (id: number, type: 'checkin' | 'refresh' | 'toggle-checkin' | 'rebind' | 'generate-token') => {
    if (type === 'rebind') {
      const target = accounts.find(a => a.id === id);
      if (target) {
        setEditingAccount(target);
        setRebindMode(true);
        setShowModal(true);
      }
      return;
    }
    
    if (type === 'generate-token') {
      if (!window.confirm("换取后将生成面板的长效访问令牌 (PAT) 并替换掉 Cookie，一劳永逸。是否继续？")) {
        return;
      }
    }

    setActionLoading({ id, type });
    try {
      if (type === 'checkin') await api.post(`/api/checkin/${id}`);
      if (type === 'refresh') await api.post(`/api/balance/refresh/${id}`);
      if (type === 'generate-token') {
        await api.post(`/api/accounts/${id}/generate-access-token`);
        showAlert('成功生成长期访问令牌');
      }
      if (type === 'toggle-checkin') {
        const acc = accounts.find(a => a.id === id);
        if (acc) {
          await api.put(`/api/accounts/${id}`, { checkin_enabled: !acc.checkin_enabled });
        }
      }
      loadData();
    } catch (err: any) {
      showAlert(`错误: ${err}`);
    } finally {
      setActionLoading(null);
    }
  };

  const openEdit = (acc?: Account) => {
    setEditingAccount(acc || null);
    setShowModal(true);
  };

  const btnPrimaryClass = "relative inline-flex items-center justify-center gap-1.5 px-4 py-2 text-[13px] font-medium text-white bg-primary rounded-sm transition-all duration-200 hover:bg-primaryHover hover:-translate-y-px hover:shadow-md active:scale-95 disabled:opacity-50 disabled:cursor-not-allowed";
  const btnSecondaryClass = "relative inline-flex items-center justify-center gap-1.5 px-3 py-1.5 text-[12px] font-medium text-textPrimary bg-surface border border-border rounded-sm transition-all duration-200 hover:bg-surfaceHover hover:-translate-y-px hover:shadow-sm active:scale-95 disabled:opacity-50 disabled:cursor-not-allowed";
  const btnDangerClass = "relative inline-flex items-center justify-center gap-1.5 px-3 py-1.5 text-[12px] font-medium text-white bg-danger rounded-sm transition-all duration-200 hover:bg-danger/90 hover:-translate-y-px hover:shadow-sm active:scale-95 disabled:opacity-50 disabled:cursor-not-allowed";

  const handleSort = (field: string) => {
    if (sortField === field) {
      setSortDirection(sortDirection === 'asc' ? 'desc' : 'asc');
    } else {
      setSortField(field);
      setSortDirection('asc');
    }
  };

  const renderSortIcon = (field: string) => {
    if (sortField !== field) return <span className="inline-block w-4" />;
    return sortDirection === 'asc' ? <ChevronUp size={14} className="inline text-primary" /> : <ChevronDown size={14} className="inline text-primary" />;
  };

  const filteredAccounts = accounts.filter(acc => {
    if (filterSiteId !== 'all' && acc.site_id.toString() !== filterSiteId) return false;

    // State comes from the backend-computed display block (single source of
    // truth); do not re-derive it from status/extra_config here.
    const state = acc.display?.state || 'abnormal';

    // Archived rows (cascade-archived by a site disable) are hidden unless the
    // archived filter is explicitly selected.
    if (filterStatus !== 'archived' && state === 'archived') return false;

    if (filterStatus !== 'all') {
      if (filterStatus === 'active_only' && (state === 'disabled' || state === 'archived')) return false;
      if (filterStatus === 'healthy' && state !== 'healthy') return false;
      if (filterStatus === 'degraded' && state !== 'degraded') return false;
      if (filterStatus === 'abnormal' && state !== 'abnormal') return false;
      if (filterStatus === 'disabled' && state !== 'disabled') return false;
      if (filterStatus === 'archived' && state !== 'archived') return false;
    }
    
    if (searchQuery) {
      const query = searchQuery.toLowerCase();
      const usernameMatch = (acc.username || '').toLowerCase().includes(query);
      const siteNameMatch = (acc.site_name || sites.find(s => s.id === acc.site_id)?.name || '').toLowerCase().includes(query);
      if (!usernameMatch && !siteNameMatch) return false;
    }
    
    return true;
  }).sort((a, b) => {
    let comparison = 0;
    if (sortField === 'id') {
      comparison = a.id - b.id;
    } else if (sortField === 'username') {
      comparison = (a.username || '').localeCompare(b.username || '');
    } else if (sortField === 'balance') {
      comparison = (a.balance || 0) - (b.balance || 0);
    } else if (sortField === 'last_checkin_at') {
      const timeA = a.last_checkin_at ? new Date(a.last_checkin_at).getTime() : 0;
      const timeB = b.last_checkin_at ? new Date(b.last_checkin_at).getTime() : 0;
      comparison = timeA - timeB;
    }
    return sortDirection === 'asc' ? comparison : -comparison;
  });

  return (
    <div className="animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-3 mb-6">
        <h2 className="text-[22px] font-bold tracking-tight text-textPrimary m-0">账户</h2>
        <button onClick={() => openEdit()} className={btnPrimaryClass}>
          <Plus size={16} /> 添加账户
        </button>
      </div>

      <div className="flex flex-wrap items-center gap-3 mb-4">
        <input
          type="text"
          placeholder="搜索账号/站点..."
          value={searchQuery}
          onChange={e => setSearchQuery(e.target.value)}
          className="px-3 py-1.5 bg-surface border border-border rounded-lg text-[13px] text-textPrimary placeholder:text-textMuted focus:outline-none focus:border-primary w-[200px]"
        />
        <select
          value={filterSiteId}
          onChange={e => setFilterSiteId(e.target.value)}
          className="px-3 py-1.5 bg-surface border border-border rounded-lg text-[13px] text-textPrimary focus:outline-none focus:border-primary"
        >
          <option value="all">所有站点</option>
          {sites.map(s => <option key={s.id} value={s.id.toString()}>{s.name}</option>)}
        </select>
        <select
          value={filterStatus}
          onChange={e => setFilterStatus(e.target.value)}
          className="px-3 py-1.5 bg-surface border border-border rounded-lg text-[13px] text-textPrimary focus:outline-none focus:border-primary"
        >
          <option value="active_only">除禁用外 (默认)</option>
          <option value="all">所有状态</option>
          <option value="healthy">正常</option>
          <option value="degraded">需关注</option>
          <option value="abnormal">异常</option>
          <option value="disabled">已禁用</option>
          <option value="archived">已归档 (站点禁用)</option>
        </select>
      </div>

      {selectedIds.length > 0 && (
        <div className="flex items-center justify-between bg-primary/10 border border-primary/20 p-3 rounded-xl mb-4 shadow-sm animate-fade-in">
          <div className="text-[13.5px] font-semibold text-primary flex items-center gap-2">
            已选择 {selectedIds.length} 个账号
          </div>
          <div className="flex items-center gap-2">
            <button disabled={batchLoading} onClick={() => handleBatchAction('refresh')} className={btnSecondaryClass}>刷新余额</button>
            <button disabled={batchLoading} onClick={() => handleBatchAction('checkin')} className={btnSecondaryClass}>签到</button>
            <button disabled={batchLoading} onClick={() => handleBatchAction('generate-token')} className={btnSecondaryClass}>获取访问令牌</button>
            <div className="w-[1px] h-4 bg-primary/20 mx-1" />
            <button disabled={batchLoading} onClick={() => handleBatchAction('enable')} className={btnSecondaryClass}>启用</button>
            <button disabled={batchLoading} onClick={() => handleBatchAction('disable')} className={btnSecondaryClass}>禁用</button>
            <div className="w-[1px] h-4 bg-primary/20 mx-1" />
            <button disabled={batchLoading} onClick={() => handleBatchAction('delete')} className={btnDangerClass}>删除</button>
          </div>
        </div>
      )}

      <div className="bg-surface rounded-xl border border-border shadow-sm overflow-x-auto">
        {loading ? (
          <div className="p-6 flex flex-col gap-3">
            {[...Array(5)].map((_, i) => (
              <div key={i} className="flex gap-4">
                <div className="bg-black/5 dark:bg-white/5 rounded w-[120px] h-4 animate-pulse" />
                <div className="bg-black/5 dark:bg-white/5 rounded w-[80px] h-4 animate-pulse" />
                <div className="bg-black/5 dark:bg-white/5 rounded w-[120px] h-4 animate-pulse" />
                <div className="bg-black/5 dark:bg-white/5 rounded w-[70px] h-4 animate-pulse" />
                <div className="bg-black/5 dark:bg-white/5 rounded flex-1 h-4 animate-pulse" />
              </div>
            ))}
          </div>
        ) : (
          <>
            {filteredAccounts.length > 0 && (
              <table className="data-table">
                <thead>
                  <tr>
                    <th className="w-11 text-center">
                      <input type="checkbox" checked={selectedIds.length === filteredAccounts.length && filteredAccounts.length > 0} onChange={(e) => toggleSelectAll(e.target.checked)} />
                    </th>
                    <th className="cursor-pointer hover:bg-black/5 dark:hover:bg-white/5 transition-colors" onClick={() => handleSort('username')}>连接名称 {renderSortIcon('username')}</th>
                    <th>站点</th>
                    <th>运行健康状态</th>
                    <th className="cursor-pointer hover:bg-black/5 dark:hover:bg-white/5 transition-colors" onClick={() => handleSort('balance')}>余额 {renderSortIcon('balance')}</th>
                    <th>已用</th>
                    <th className="cursor-pointer hover:bg-black/5 dark:hover:bg-white/5 transition-colors" onClick={() => handleSort('last_checkin_at')}>签到 {renderSortIcon('last_checkin_at')}</th>
                    <th className="text-center w-[220px]">操作</th>
                  </tr>
                </thead>
                <tbody>
                  {filteredAccounts.map(acc => {
                    // Canonical state/label/reason/source computed by the backend.
                    const runtimeState = acc.display?.state || 'abnormal';
                    const runtimeReason = acc.display?.reason || '';
                    const runtimeSource = acc.display?.source || '';
                    const isRowLoading = actionLoading?.id === acc.id;
                    const isToggleLoading = isRowLoading && actionLoading?.type === 'toggle-checkin';
                    const isCheckinLoading = isRowLoading && actionLoading?.type === 'checkin';
                    const isRefreshLoading = isRowLoading && actionLoading?.type === 'refresh';
                    const isGenTokenLoading = isRowLoading && actionLoading?.type === 'generate-token';
                    return (
                    <tr key={acc.id} className={`group animate-slide-up ${selectedIds.includes(acc.id) ? '!bg-primary/5' : ''}`}>
                      <td className="text-center">
                        <input
                          type="checkbox"
                          checked={selectedIds.includes(acc.id)}
                          onChange={(e) => toggleSelect(acc.id, e.target.checked)}
                        />
                      </td>
                      <td className="text-textPrimary">
                        {/^(sub2api|new-api(-v\d+)?|newapi-runanytime|agentrouter)$/i.test(acc.site_platform?.trim() || '') ? (
                          <button type="button" onClick={() => setDetailAccount(acc)} className="font-semibold text-primary hover:underline text-left" title="打开账号详情">
                            {acc.username || `Account #${acc.id}`}
                          </button>
                        ) : (
                          <div className="font-semibold">{acc.username || `Account #${acc.id}`}</div>
                        )}
                        <div className="flex gap-1 mt-1">
                          <span className={`inline-flex items-center px-1.5 py-0.5 rounded-sm text-[10px] font-medium ${
                            resolveAccountCredentialMode(acc) === "apikey" 
                              ? "bg-warningSoft text-warning" 
                              : isCookieBased(acc)
                                ? "bg-infoSoft text-info"
                                : "bg-teal-100 text-teal-600 dark:bg-teal-900/40 dark:text-teal-400"
                          }`}>
                            {resolveAccountCredentialMode(acc) === "apikey" 
                              ? "API Key" 
                              : isCookieBased(acc)
                                ? "Cookie"
                                : "访问令牌"}
                          </span>
                          {parseAccountExtraConfig(acc)?.proxyUrl && (
                            <span className="inline-flex items-center px-1.5 py-0.5 rounded-sm text-[10px] font-medium bg-purple-100 text-purple-600 dark:bg-purple-900/40 dark:text-purple-400">
                              代理
                            </span>
                          )}
                        </div>
                      </td>
                      <td>
                        <span className="inline-flex items-center px-2 py-0.5 rounded-sm text-[11px] font-medium bg-black/5 text-textSecondary dark:bg-white/5">
                          {acc.site_name || sites.find(s => s.id === acc.site_id)?.name || `Site #${acc.site_id}`}
                        </span>
                        {acc.site_platform && (
                          <div className="mt-1 text-[10px] text-textMuted">
                            {acc.site_platform}
                          </div>
                        )}
                      </td>
                      <td>
                        <div className="flex flex-col gap-1.5 items-start max-w-[180px]" title={runtimeReason}>
                          <div className="flex items-center gap-1.5">
                            <span
                              className={`inline-flex items-center px-2 py-0.5 rounded-full text-[12px] font-medium ${
                                runtimeState === 'healthy'
                                  ? 'bg-successSoft text-success'
                                  : runtimeState === 'degraded'
                                    ? 'bg-warningSoft text-warning'
                                    : runtimeState === 'disabled'
                                      ? 'bg-black/5 text-textSecondary dark:bg-white/5'
                                    : runtimeState === 'archived'
                                      ? 'bg-gray-200 text-gray-500 dark:bg-gray-700 dark:text-gray-400'
                                      : 'bg-dangerSoft text-danger'
                              }`}
                            >
                              {acc.display?.label || '异常'}
                            </span>
                            {runtimeSource && (
                              <span className="text-[11px] text-textMuted">{runtimeSource}</span>
                            )}
                          </div>
                          <span className="w-full truncate text-[11px] text-textMuted">{runtimeReason}</span>
                        </div>
                      </td>
                      <td className="font-mono">
                        <div className="font-semibold text-textPrimary">
                          ${(acc.balance || 0).toFixed(2)}
                        </div>
                      </td>
                      <td className="font-mono text-[12px]">
                        <div>${(acc.balance_used || 0).toFixed(2)}</div>
                      </td>
                      <td>
                        <div className="text-[12px] text-textSecondary leading-relaxed">
                          {acc.last_checkin_at ? (
                            <>
                              <div className="text-success font-medium">签到成功</div>
                              <div>{format(new Date(acc.last_checkin_at), 'yyyy-MM-dd HH:mm')}</div>
                            </>
                          ) : (
                            <div className="text-textMuted">暂无签到记录</div>
                          )}
                        </div>
                      </td>
                      <td className="text-center">
                        <div className="flex items-center justify-center gap-1.5 transition-opacity">
                          <button
                            type="button"
                            className={`inline-flex items-center justify-center gap-1 px-2 py-0.5 text-[11px] font-bold rounded transition-all duration-150 ${acc.checkin_enabled ? "bg-green-100 text-green-700 border border-green-300 hover:bg-green-200" : "bg-gray-100 text-gray-500 border border-gray-200 hover:bg-gray-200 dark:bg-gray-800 dark:border-gray-700 dark:text-gray-400 dark:hover:bg-gray-700"} disabled:opacity-60 disabled:cursor-not-allowed`}
                            onClick={() => handleAction(acc.id, 'toggle-checkin')}
                            disabled={isRowLoading}
                            title={acc.checkin_enabled ? '已开启自动签到' : '已关闭自动签到'}
                          >
                            {isToggleLoading ? (
                              <span className="w-2.5 h-2.5 border-2 border-current/20 border-t-current rounded-full animate-spin" />
                            ) : acc.checkin_enabled ? (
                              <span>ON</span>
                            ) : (
                              <span>OFF</span>
                            )}
                          </button>
                          <div className="w-[1px] h-3 bg-border" />
                          <button onClick={() => handleAction(acc.id, 'checkin')} disabled={isRowLoading} className="p-1.5 text-warning hover:text-warning/80 hover:bg-warning/10 rounded-md transition-colors disabled:opacity-50" title="手动签到">
                            {isCheckinLoading ? <span className="w-4 h-4 border-2 border-warning/20 border-t-warning rounded-full animate-spin inline-block align-middle" /> : <CalendarCheck size={16} />}
                          </button>
                          <button onClick={() => handleAction(acc.id, 'refresh')} disabled={isRowLoading} className="p-1.5 text-info hover:text-info/80 hover:bg-info/10 rounded-md transition-colors disabled:opacity-50" title="刷新余额">
                            {isRefreshLoading ? <span className="w-4 h-4 border-2 border-info/20 border-t-info rounded-full animate-spin inline-block align-middle" /> : <RefreshCw size={16} />}
                          </button>
                          <button onClick={() => handleAction(acc.id, 'rebind')} disabled={isRowLoading} className="p-1.5 text-primary hover:text-primaryHover hover:bg-primary/10 rounded-md transition-colors disabled:opacity-50" title="换绑">
                            <LinkIcon size={16} />
                          </button>
                          {/^(sub2api|new-api(-v\d+)?|newapi-runanytime|agentrouter)$/i.test(acc.site_platform?.trim() || '') && (
                            <button type="button" onClick={() => setDetailAccount(acc)} className="p-1.5 text-primary hover:bg-primary/10 rounded-md transition-colors" title="账号详情 / API Key / 模型" aria-label="打开账号详情"><List size={16} /></button>
                          )}
                          {isCookieBased(acc) && /^(new-api(-v\d+)?|newapi-runanytime|agentrouter)$/i.test(acc.site_platform?.trim() || '') && (
                            <button onClick={() => handleAction(acc.id, 'generate-token')} disabled={isRowLoading} className="p-1.5 text-purple-600 hover:text-purple-800 hover:bg-purple-100 dark:text-purple-400 dark:hover:bg-purple-900/30 rounded-md transition-colors disabled:opacity-50" title="将 Cookie 换取为永久访问令牌">
                              {isGenTokenLoading ? <span className="w-4 h-4 border-2 border-purple-400/20 border-t-purple-400 rounded-full animate-spin inline-block align-middle" /> : <Key size={16} />}
                            </button>
                          )}
                          <div className="w-[1px] h-3 bg-border mx-0.5" />
                          <button onClick={() => openEdit(acc)} className="p-1.5 text-textSecondary hover:text-primary hover:bg-primary/10 rounded-md transition-colors" title="编辑">
                            <Edit2 size={16} />
                          </button>
                          <button onClick={() => handleDelete(acc.id)} className="p-1.5 text-textSecondary hover:text-danger hover:bg-danger/10 rounded-md transition-colors" title="删除">
                            <Trash2 size={16} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )})}
                </tbody>
              </table>
            )}
            {filteredAccounts.length === 0 && (
              <div className="flex flex-col items-center justify-center p-16 text-center">
                <svg className="w-16 h-16 text-textMuted mb-4 opacity-50" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1} d="M12 4.354a4 4 0 110 5.292M15 21H3v-1a6 6 0 0112 0v1zm0 0h6v-1a6 6 0 00-9-5.197M13 7a4 4 0 11-8 0 4 4 0 018 0z" />
                </svg>
                <div className="text-[16px] font-semibold text-textPrimary mb-1">暂无账户</div>
                <div className="text-[13px] text-textSecondary">点击右上角“添加账户”按钮创建</div>
              </div>
            )}
          </>
        )}
      </div>

      {detailAccount && (
        <AccountDetails key={detailAccount.id} account={detailAccount} onClose={() => setDetailAccount(null)} onChanged={loadData} />
      )}
      {showModal && (
        <AccountModal
          account={editingAccount}
          isRebind={rebindMode}
          sites={sites}
          onClose={() => {
            setShowModal(false);
            setRebindMode(false);
          }}
          onSaved={() => {
            setShowModal(false);
            setRebindMode(false);
            loadData();
          }}
        />
      )}

    </div>
  );
}

function AccountModal({ account, isRebind, sites, onClose, onSaved }: any) {
  const { showAlert } = useAlert();
  const accountConfig = parseAccountExtraConfig(account);
  const [mode, setMode] = useState<'login' | 'session' | 'apikey'>(account ? (accountConfig.credentialMode === 'apikey' ? 'apikey' : 'session') : 'login');
  const [formData, setFormData] = useState({
    site_id: account?.site_id || (sites[0]?.id ?? 0),
    username: account?.username || '',
    password: '',
    access_token: account?.access_token || '',
    api_token: account?.api_token || '',
    platform_user_id: accountConfig.platformUserId || '',
    status: account?.status || 'active',
    checkin_enabled: account?.checkin_enabled ?? true,
    proxy_url: accountConfig.proxyUrl || '',
    use_system_proxy: accountConfig.useSystemProxy || false,
    checkin_credential: accountConfig.checkin_credential || '',
    skip_model_fetch: false,
    refresh_token: accountConfig.sub2apiAuth?.refreshToken || '',
    refresh_cookie: accountConfig.newApiV1Auth?.refreshCookie || '',
    token_expires_at: (accountConfig.managedAuth?.tokenExpiresAt ?? accountConfig.sub2apiAuth?.tokenExpiresAt)?.toString() || '',
  });
  const [loading, setLoading] = useState(false);
  const [verifyLoading, setVerifyLoading] = useState(false);
  const [loginTempToken, setLoginTempToken] = useState('');
  const [totpCode, setTotpCode] = useState('');
  // The managed refresh credential and its expiry rotate on the server every few
  // minutes, so the values this form was loaded with go stale while it is open.
  // Resubmitting them would overwrite a rotated credential with an old one, which
  // upstream (new-api) treats as a replayed refresh token. Remember what was loaded
  // and only send these fields when the operator actually edited them.
  const loadedManagedAuth = useRef({
    refresh_token: (accountConfig.sub2apiAuth?.refreshToken || '').trim(),
    refresh_cookie: (accountConfig.newApiV1Auth?.refreshCookie || '').trim(),
    token_expires_at: (accountConfig.managedAuth?.tokenExpiresAt ?? accountConfig.sub2apiAuth?.tokenExpiresAt)?.toString() || '',
  });
  const [verifyResult, setVerifyResult] = useState<{ success: boolean; tokenType?: string; needsUserId?: boolean; shieldBlocked?: boolean; message?: string; modelCount?: number; models?: string[] } | null>(null);

  const parsedApiKeys = mode === 'apikey' && formData.api_token ? formData.api_token.split(/[\n, ]+/).map((k: string) => k.trim()).filter(Boolean) : [];
  const isBatchApiKeyInput = mode === 'apikey' && parsedApiKeys.length > 1;
  const currentSite = sites.find((s: Site) => s.id === formData.site_id);
  const isSub2Api = currentSite?.platform === 'sub2api';
  const isNewApiV1 = currentSite?.platform === 'new-api-v1';
  const isManagedSession = isSub2Api || isNewApiV1;

  useEffect(() => {
    setVerifyResult(null);
    setLoginTempToken('');
    setTotpCode('');
  }, [formData.site_id]);

  const handleVerify = async () => {
    const tokenToVerify = mode === 'apikey' ? formData.api_token.trim() : formData.access_token.trim();
    if (!tokenToVerify) {
      showAlert('请先输入 Token');
      return;
    }
    if (isBatchApiKeyInput) {
      showAlert(`检测到 ${parsedApiKeys.length} 个 API Key，批量模式会在添加时逐条校验`);
      return;
    }
    setVerifyLoading(true);
    setVerifyResult(null);
    try {
      const res = await api.post('/api/accounts/verify-token', {
        siteId: Number(formData.site_id),
        accessToken: tokenToVerify,
        platformUserId: formData.platform_user_id ? Number(formData.platform_user_id) : undefined,
        credentialMode: mode,
      });
      
      const result = res as any;
      setVerifyResult(result);

      if (result.success) {
        if (result.userInfo?.username || result.apiToken) {
          setFormData(prev => ({
            ...prev,
            username: result.userInfo?.username || prev.username,
            api_token: result.apiToken || prev.api_token
          }));
        }
        if (result.tokenType === 'apikey') {
          showAlert(`API Key 验证成功! 共识别到 ${result.modelCount} 个可用模型`);
        } else {
          showAlert(`站点访问令牌验证成功! ${result.userInfo?.username ? '用户名: ' + result.userInfo.username : ''}`);
        }
      } else if (result.message) {
        showAlert(`验证失败: ${result.message}`);
      }
    } catch (err: any) {
      const payload = getErrorPayload(err);
      const errMsg = getErrorMessage(err);
      setVerifyResult({
        success: false,
        message: errMsg,
        needsUserId: Boolean(payload?.needsUserId) || errMsg.includes('New-API-User') || errMsg.toLowerCase().includes('user id'),
        shieldBlocked: Boolean(payload?.shieldBlocked) || isShieldBlockedMessage(errMsg),
      });
      showAlert(`验证报错: ${errMsg}`);
    } finally {
      setVerifyLoading(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const accessToken = formData.access_token.trim();
    const apiToken = formData.api_token.trim();
    const username = formData.username.trim();
    const proxyUrl = formData.proxy_url.trim();
    const checkinCredential = formData.checkin_credential.trim();
    const refreshToken = formData.refresh_token.trim();
    const refreshCookie = formData.refresh_cookie.trim();
    
    const savedCredential = account
      ? (mode === 'apikey' ? (account.api_token || '') : (account.access_token || '')).trim()
      : '';
    const isTokenChanged = !!account && (mode === 'apikey' ? apiToken : accessToken) !== savedCredential;
    
    if (mode !== 'login' && !(mode === 'apikey' ? apiToken : accessToken)) {
      showAlert('请先输入 Token');
      return;
    }

    if (mode !== 'login' && !account && !isBatchApiKeyInput && !verifyResult?.success && !formData.skip_model_fetch) {
      showAlert('请先验证 Token 成功后再添加账号');
      return;
    }

    if (account && isTokenChanged && !verifyResult?.success && mode !== 'login') {
      // 允许跳过验证强制保存：Token 可能暂时无法验证（站点维护、反爬拦截等），
      // 后端保存时也不会强制校验，交由用户自行确认。
      const forceSave = window.confirm(
        '检测到 Token 修改，但未验证或验证失败。\n\n建议先点击「验证 Token」确认有效性。\n是否跳过验证并强制保存？'
      );
      if (!forceSave) return;
    }

    setLoading(true);
    try {
      if (mode === 'login') {
        const loginPassword = formData.password;
        const loginPayload = loginTempToken && isSub2Api ? {
          site_id: Number(formData.site_id),
          account_id: account?.id,
          username,
          password: loginPassword,
          login_step: '2fa',
          temp_token: loginTempToken,
          totp_code: totpCode,
        } : {
          site_id: Number(formData.site_id),
          account_id: account?.id,
          username,
          password: loginPassword,
        };
        const response = await api.post('/api/accounts/login', loginPayload) as any;
        if (response?.requires_2fa) {
          setLoginTempToken(response.temp_token || '');
          setTotpCode('');
          showAlert('此 Sub2API 账号需要两步验证，请输入当前 6 位验证码。');
          setLoading(false);
          return;
        }
        setLoginTempToken('');
        setTotpCode('');
        setFormData(prev => ({ ...prev, password: '' }));
        const tokenCount = Number(response.tokenCount || 0);
        if (response.api_token_found) {
          showAlert(tokenCount > 0 ? `成功登录并同步 ${tokenCount} 个 API 令牌！` : '成功登录并获取 API 令牌！');
        } else {
          showAlert('成功登录，但未找到活跃的 API 令牌。');
        }
      } else {
        // Token mode
        const payload: Record<string, unknown> = {
          site_id: Number(formData.site_id),
          username,
          access_token: accessToken,
          apiTokens: isBatchApiKeyInput ? parsedApiKeys : undefined,
          api_token: apiToken,
          checkin_enabled: formData.checkin_enabled,
          status: formData.status,
          platformUserId: formData.platform_user_id ? Number(formData.platform_user_id) : null,
          credentialMode: mode,
          proxyUrl,
          useSystemProxy: formData.use_system_proxy,
          checkin_credential: checkinCredential,
          skipModelFetch: formData.skip_model_fetch,
        };
        // Omitting an untouched field leaves whatever the refresher stored in place.
        if (!account || refreshToken !== loadedManagedAuth.current.refresh_token) {
          payload.refreshToken = refreshToken;
        }
        if (!account || refreshCookie !== loadedManagedAuth.current.refresh_cookie) {
          payload.refreshCookie = refreshCookie;
        }
        if (!account || formData.token_expires_at !== loadedManagedAuth.current.token_expires_at) {
          payload.tokenExpiresAt = formData.token_expires_at ? Number(formData.token_expires_at) : null;
        }

        if (account) {
          if (isTokenChanged && mode === 'session') {
            // Only submit refresh credentials that the operator actually edited.
            // The managed refresher rotates them in the background; echoing the
            // value this form was loaded with would overwrite a rotated token and
            // the next refresh would look like a replay of a one-time credential.
            const rebindPayload: Record<string, unknown> = {
              accessToken,
              platformUserId: formData.platform_user_id ? Number(formData.platform_user_id) : 0,
            };
            if (refreshToken !== loadedManagedAuth.current.refresh_token) {
              rebindPayload.refreshToken = refreshToken;
            }
            if (refreshCookie !== loadedManagedAuth.current.refresh_cookie) {
              rebindPayload.refreshCookie = refreshCookie;
            }
            if (formData.token_expires_at !== loadedManagedAuth.current.token_expires_at) {
              rebindPayload.tokenExpiresAt = formData.token_expires_at ? Number(formData.token_expires_at) : 0;
            }
            await api.post(`/api/accounts/${account.id}/rebind-session`, rebindPayload);
          }
          await api.put(`/api/accounts/${account.id}`, payload);
        } else {
          const res = await api.post('/api/accounts', payload);
          if ((res as any)?.batch) {
             showAlert(`批量添加完成：成功 ${(res as any).createdCount}，失败 ${(res as any).failedCount}`);
          }
        }
      }
      onSaved();
    } catch (err: any) {
      const errMsg = getErrorMessage(err);
      showAlert(`错误: ${errMsg}`);
      setLoading(false);
    }
  };

  const inputClass = "w-full px-3.5 py-2.5 bg-background border border-border rounded-lg text-[13px] text-textPrimary placeholder:text-textMuted focus:outline-none focus:border-primary focus:ring-1 focus:ring-primary/30 transition-all font-mono";

  return (
    <Modal title={account ? (isRebind ? '换绑 / 编辑账户' : '编辑账户') : '添加账户'} onClose={onClose}>
      <div className="p-6">
        <div className="flex bg-black/5 dark:bg-white/5 p-1 rounded-xl mb-6">
          <button
            type="button"
            onClick={() => { setMode('login'); setLoginTempToken(''); setTotpCode(''); setFormData(prev => ({ ...prev, password: '' })); setVerifyResult(null); }}
            className={`flex-1 py-1.5 text-[13px] font-medium rounded-lg transition-all disabled:opacity-40 disabled:cursor-not-allowed ${mode === 'login' ? 'bg-surface text-primary shadow-sm font-semibold' : 'text-textMuted hover:text-textPrimary bg-transparent'}`}
          >
            账号密码
          </button>
          <button
            type="button"
            onClick={() => { setMode('session'); setVerifyResult(null); }}
            className={`flex-1 py-1.5 text-[13px] font-medium rounded-lg transition-all ${mode === 'session' ? 'bg-surface text-primary shadow-sm font-semibold' : 'text-textMuted hover:text-textPrimary bg-transparent'}`}
          >
            站点访问令牌
          </button>
          <button
            type="button"
            onClick={() => { setMode('apikey'); setVerifyResult(null); }}
            className={`flex-1 py-1.5 text-[13px] font-medium rounded-lg transition-all ${mode === 'apikey' ? 'bg-surface text-primary shadow-sm font-semibold' : 'text-textMuted hover:text-textPrimary bg-transparent'}`}
          >
            模型 API Key
          </button>
        </div>

        <form id="account-form" onSubmit={handleSubmit} className="flex flex-col gap-4">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <select className={inputClass} value={formData.site_id} onChange={e => {
              const siteId = Number(e.target.value);
              setFormData(prev => ({ ...prev, site_id: siteId, password: '' }));
              setVerifyResult(null);
              setLoginTempToken('');
              setTotpCode('');
            }}>
              {sites.map((s: Site) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>

            <input required={mode === 'login'} type={mode === 'login' && isSub2Api ? 'email' : 'text'} className={inputClass} value={formData.username} onChange={e => setFormData({ ...formData, username: e.target.value })} placeholder={mode === 'login' && isSub2Api ? 'Sub2API 邮箱' : `用户名 / 连接名称 ${mode !== 'login' ? '(可选)' : ''}`} disabled={!!account && mode === 'login' && !isSub2Api} />

            {mode === 'login' ? (
              <>
                <input required type="password" className={inputClass} value={formData.password} onChange={e => setFormData({ ...formData, password: e.target.value })} placeholder={account ? "密码 (用于重新登录)" : "密码"} />
                {loginTempToken && isSub2Api && (
                  <input required type="text" inputMode="numeric" autoComplete="one-time-code" maxLength={6} className={inputClass} value={totpCode} onChange={e => setTotpCode(e.target.value.replace(/\D/g, '').slice(0, 6))} placeholder="6 位两步验证码" />
                )}
              </>
            ) : (
              <>
                {mode === 'session' ? (
                  <textarea required className={`${inputClass} min-h-[96px] resize-y col-span-1 sm:col-span-2`} value={formData.access_token} onChange={e => { setFormData({ ...formData, access_token: e.target.value }); setVerifyResult(null); }} placeholder="粘贴站点的访问令牌 (Access Token) 或 Session Cookie" />
                ) : (
                  <textarea required className={`${inputClass} min-h-[80px] resize-y col-span-1 sm:col-span-2`} value={formData.api_token} onChange={e => { setFormData({ ...formData, api_token: e.target.value }); setVerifyResult(null); }} placeholder={account ? "模型 API Key" : "粘贴模型 API Key，通常以 sk- 开头 (支持换行/逗号批量粘贴)"} />
                )}
                
                {mode === 'session' && (
                  <input type="text" className={inputClass} value={formData.api_token} onChange={e => setFormData({ ...formData, api_token: e.target.value })} placeholder="模型 API Key (可选，验证成功时系统会尝试自动获取)" />
                )}
                
                <input type="text" inputMode="numeric" className={inputClass} value={formData.platform_user_id} onChange={e => { setFormData({ ...formData, platform_user_id: e.target.value.replace(/\D/g, '') }); setVerifyResult(null); }} placeholder="用户 ID (可选，部分站点需要)" />
                {mode === 'session' && isManagedSession && (
                  <>
                    {isSub2Api && (
                      <input type="text" className={inputClass} value={formData.refresh_token} onChange={e => setFormData({ ...formData, refresh_token: e.target.value })} placeholder="Sub2API refresh_token (可选)" />
                    )}
                    {isNewApiV1 && (
                      <input type="text" className={inputClass} value={formData.refresh_cookie} onChange={e => setFormData({ ...formData, refresh_cookie: e.target.value })} placeholder="new_api_refresh Cookie (可选，用于后台续期)" />
                    )}
                    <input type="number" className={inputClass} value={formData.token_expires_at} onChange={e => setFormData({ ...formData, token_expires_at: e.target.value })} placeholder="token_expires_at (可选，JWT 会自动识别)" />
                  </>
                )}
                <input type="url" className={inputClass} value={formData.proxy_url} onChange={e => setFormData({ ...formData, proxy_url: e.target.value })} placeholder="代理 URL (可选)" />
                
                {mode === 'session' && (
                  <input type="text" className={inputClass} value={formData.checkin_credential} onChange={e => setFormData({ ...formData, checkin_credential: e.target.value })} placeholder="独立签到凭据 (可选)" />
                )}
              </>
            )}

            {mode !== 'login' && (
              <select className={inputClass} value={formData.status} onChange={e => setFormData({ ...formData, status: e.target.value })}>
                <option value="active">启用状态: 启用</option>
                <option value="expired">启用状态: 令牌失效</option>
                <option value="disabled">启用状态: 禁用</option>
              </select>
            )}
          </div>
          
          {parsedApiKeys.length > 0 && (
             <div className="text-[12px] text-textMuted mt-[-4px]">已识别 {parsedApiKeys.length} 个 API Key{isBatchApiKeyInput ? '，添加时会逐条创建同站点连接并参与轮询' : ''}</div>
          )}

          {verifyResult && verifyResult.success && verifyResult.tokenType === "apikey" && (
            <div className="p-3 bg-blue-50 dark:bg-blue-900/20 text-blue-800 dark:text-blue-300 rounded-lg text-[13px] border border-blue-200 dark:border-blue-800">
              <div className="font-semibold mb-1">API Key 验证成功</div>
              <div>可用模型: <strong>{verifyResult.modelCount} 个</strong></div>
            </div>
          )}
          {verifyResult && verifyResult.success && verifyResult.tokenType === "session" && (
            <div className="p-3 bg-blue-50 dark:bg-blue-900/20 text-blue-800 dark:text-blue-300 rounded-lg text-[13px] border border-blue-200 dark:border-blue-800">
              <div className="font-semibold mb-1">站点访问令牌验证成功</div>
            </div>
          )}
          {verifyResult && !verifyResult.success && verifyResult.needsUserId && (
            <div className="p-3 bg-yellow-50 dark:bg-yellow-900/20 text-yellow-800 dark:text-yellow-300 rounded-lg text-[13px] border border-yellow-200 dark:border-yellow-800">
              <div className="font-semibold">此站点要求用户 ID，请补充后重新验证</div>
              {verifyResult.message && <div className="opacity-80 mt-1">{verifyResult.message}</div>}
            </div>
          )}
          {verifyResult && !verifyResult.success && !verifyResult.needsUserId && (
            <div className="p-3 bg-red-50 dark:bg-red-900/20 text-red-800 dark:text-red-300 rounded-lg text-[13px] border border-red-200 dark:border-red-800">
              <div className="font-semibold">{verifyResult.shieldBlocked ? '站点存在人机验证或反爬拦截' : 'Token 无效或已过期'}</div>
              <div className="opacity-80 mt-1">{verifyResult.message}</div>
            </div>
          )}

          {mode === 'login' && (
            <p className="text-[12px] text-textMuted mt-[-8px]">{isSub2Api ? 'Sub2API 使用邮箱登录；密码将加密保存，用于 refresh_token 失效后的自动重新登录。若账号启用了两步验证，请按提示输入动态验证码。' : account ? '重新登录后将更新 Token 及签到状态。密码将被加密存储。' : '密码用于自动刷新令牌。它将被加密存储。'}</p>
          )}

          <div className="flex flex-wrap items-center gap-x-6 gap-y-3 mt-2">
            <div className="flex items-center gap-2">
              <input
                type="checkbox"
                id="checkin_enabled"
                className="w-4 h-4 text-primary bg-background border-border rounded focus:ring-primary focus:ring-2"
                checked={formData.checkin_enabled}
                onChange={e => setFormData({ ...formData, checkin_enabled: e.target.checked })}
              />
              <label htmlFor="checkin_enabled" className="text-[13px] font-medium text-textPrimary cursor-pointer select-none">开启自动签到</label>
            </div>

            {mode !== 'login' && (
              <div className="flex items-center gap-2">
                <input
                  type="checkbox"
                  id="use_system_proxy"
                  className="w-4 h-4 text-primary bg-background border-border rounded focus:ring-primary focus:ring-2"
                  checked={formData.use_system_proxy}
                  onChange={e => setFormData({ ...formData, use_system_proxy: e.target.checked })}
                />
                <label htmlFor="use_system_proxy" className="text-[13px] font-medium text-textPrimary cursor-pointer select-none">使用系统代理</label>
              </div>
            )}
            
            {mode === 'apikey' && (
              <div className="flex items-center gap-2">
                <input
                  type="checkbox"
                  id="skip_model_fetch"
                  className="w-4 h-4 text-primary bg-background border-border rounded focus:ring-primary focus:ring-2"
                  checked={formData.skip_model_fetch}
                  onChange={e => setFormData({ ...formData, skip_model_fetch: e.target.checked })}
                />
                <label htmlFor="skip_model_fetch" className="text-[13px] font-medium text-textPrimary cursor-pointer select-none">跳过模型验证（直接添加 API Key）</label>
              </div>
            )}
          </div>
        </form>
      </div>

      <div className="flex items-center justify-end gap-3 px-6 py-4 border-t border-border bg-black/5 dark:bg-white/5 rounded-b-2xl">
        {mode !== 'login' && (
          <button type="button" onClick={handleVerify} disabled={verifyLoading || isBatchApiKeyInput} className="mr-auto px-4 py-2 text-[13px] font-medium text-primary hover:text-primaryHover transition-colors disabled:opacity-50">
            {verifyLoading ? '验证中...' : (isBatchApiKeyInput ? '批量添加时校验' : '验证 Token')}
          </button>
        )}
        <button type="button" onClick={onClose} className="px-4 py-2 text-[13px] font-medium text-textSecondary hover:text-textPrimary transition-colors">取消</button>
        <button type="submit" form="account-form" disabled={loading} className="relative inline-flex items-center justify-center gap-1.5 px-5 py-2 text-[13px] font-medium text-white bg-primary rounded-md transition-all duration-200 hover:bg-primaryHover hover:-translate-y-px hover:shadow-md active:scale-95 disabled:opacity-50 disabled:cursor-not-allowed">
          {loading ? '保存中...' : (isBatchApiKeyInput ? '批量添加连接' : '保存')}
        </button>
      </div>
    </Modal>
  );
}
