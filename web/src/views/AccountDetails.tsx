import { useEffect, useState } from 'react';
import { Copy, Eye, EyeOff, Key, Plus, RefreshCw, Trash2 } from 'lucide-react';
import {
  createAccountPlatformToken, deleteAccountPlatformToken, getAccountPlatformDetails,
  revealAccountPlatformToken, syncAccountPlatformModels,
} from '../api';
import type { Account, AccountPlatformDetails, ManagedAccountToken } from '../api';
import { Modal } from '../components/Modal';
import { extractErrorMessage } from '../utils';

interface Props {
  account: Account;
  onClose: () => void;
  onChanged: () => void;
}

const buttonClass = 'inline-flex items-center justify-center gap-1.5 rounded-lg border border-border bg-surface px-3 py-2 text-[12px] text-textPrimary hover:bg-primary/5 disabled:cursor-not-allowed disabled:opacity-50';
const inputClass = 'w-full rounded-lg border border-border bg-background px-3 py-2 text-[13px] text-textPrimary focus:border-primary focus:outline-none';

export default function AccountDetails({ account, onClose, onChanged }: Props) {
  const [details, setDetails] = useState<AccountPlatformDetails | null>(null);
  const [loading, setLoading] = useState(true);
  const [action, setAction] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [name, setName] = useState('');
  const [group, setGroup] = useState('');
  const [modelTokenId, setModelTokenId] = useState('');
  const [keys, setKeys] = useState<Record<string, string>>({});
  const [visible, setVisible] = useState<Record<string, boolean>>({});
  const [modelQuery, setModelQuery] = useState('');
  const needsSession = !account.access_token?.trim();

  const loadDetails = async () => {
    const result = await getAccountPlatformDetails(account.id) as unknown as AccountPlatformDetails;
    setDetails(result);
    setModelTokenId(previous => result.tokens?.some(token => token.id === previous) ? previous : '');
    return result;
  };

  useEffect(() => {
    let active = true;
    getAccountPlatformDetails(account.id).then(response => {
      if (active) setDetails(response as unknown as AccountPlatformDetails);
    }).catch(err => {
      if (active) setError(extractErrorMessage(err));
    }).finally(() => {
      if (active) setLoading(false);
    });
    return () => { active = false; };
  }, [account.id]);

  const runAction = async (label: string, perform: () => Promise<void>) => {
    if (action) return;
    setAction(label);
    setError('');
    setNotice('');
    try {
      await perform();
    } catch (err) {
      setError(extractErrorMessage(err));
    } finally {
      setAction('');
    }
  };

  const readKey = async (token: ManagedAccountToken) => {
    if (keys[token.id]) return keys[token.id];
    const result = await revealAccountPlatformToken(account.id, token.id) as unknown as { key: string };
    if (!result.key) throw new Error('上游未返回完整 API Key');
    setKeys(previous => ({ ...previous, [token.id]: result.key }));
    onChanged();
    return result.key;
  };

  const handleReveal = (token: ManagedAccountToken) => {
    if (visible[token.id]) {
      setVisible(previous => ({ ...previous, [token.id]: false }));
      return;
    }
    void runAction(`reveal-${token.id}`, async () => {
      await readKey(token);
      setVisible(previous => ({ ...previous, [token.id]: true }));
    });
  };

  const handleCopy = (token: ManagedAccountToken) => void runAction(`copy-${token.id}`, async () => {
    const key = await readKey(token);
    if (!navigator.clipboard?.writeText) {
      setVisible(previous => ({ ...previous, [token.id]: true }));
      throw new Error('当前浏览器无法写入剪贴板，已显示密钥，请手动复制');
    }
    try {
      await navigator.clipboard.writeText(key);
    } catch {
      setVisible(previous => ({ ...previous, [token.id]: true }));
      throw new Error('复制失败，已显示密钥，请手动复制');
    }
    setNotice('API Key 已复制');
  });

  const handleCreate = () => void runAction('create', async () => {
    const created = await createAccountPlatformToken(account.id, name.trim(), group) as unknown as ManagedAccountToken & { key?: string; warning?: string };
    if (created.key) setKeys(previous => ({ ...previous, [created.id]: created.key! }));
    setName('');
    setNotice(created.warning || 'API Key 已创建');
    onChanged();
    await loadDetails();
  });

  const handleDelete = (token: ManagedAccountToken) => {
    if (!window.confirm(`确定要在上游删除 API Key「${token.name}」吗？使用此密钥的应用将无法继续访问。`)) return;
    void runAction(`delete-${token.id}`, async () => {
      await deleteAccountPlatformToken(account.id, token.id);
      setKeys(previous => { const next = { ...previous }; delete next[token.id]; return next; });
      setVisible(previous => { const next = { ...previous }; delete next[token.id]; return next; });
      onChanged();
      await loadDetails();
      setNotice('API Key 已删除');
    });
  };

  const handleSyncModels = () => void runAction('models', async () => {
    const result = await syncAccountPlatformModels(account.id, modelTokenId) as unknown as { models: string[]; modelsAt: string };
    setDetails(previous => ({
      ...(previous || { tokens: [] }), models: result.models || [], modelsAt: result.modelsAt,
    }));
    setNotice(`已拉取 ${result.models.length} 个模型`);
    onChanged();
  });

  const info = details?.info;
  const groups = info?.groups || [];
  const tokens = details?.tokens || [];
  const models = details?.models || [];
  const filteredModels = models.filter(model => model.toLowerCase().includes(modelQuery.toLowerCase()));
  const isSub2 = account.site_platform?.toLowerCase() === 'sub2api';
  const busy = loading || !!action;

  return (
    <Modal title={`账号详情 · ${account.username || `Account #${account.id}`}`} onClose={onClose} maxWidth={980}>
      <div className="max-h-[82vh] overflow-y-auto p-5 sm:p-6 space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="text-[13px] text-textSecondary">
            <span className="font-semibold text-textPrimary">{account.site_name}</span>
            <span className="ml-2">{account.site_platform}</span>
            {account.site_url && <a href={account.site_url} target="_blank" rel="noreferrer" className="ml-3 text-primary hover:underline">打开站点</a>}
          </div>
          <button className={buttonClass} disabled={busy || needsSession} onClick={() => void runAction('refresh', async () => {
            setKeys({}); setVisible({});
            await loadDetails();
            onChanged();
          })}>
            <RefreshCw size={14} className={action === 'refresh' ? 'animate-spin' : ''} /> 刷新账号信息
          </button>
        </div>

        {needsSession && <p className="rounded-lg bg-warningSoft px-4 py-3 text-[13px] text-warning">查看平台用户信息和管理 API Key 需要面板会话，请从账号列表的“换绑”入口登录或绑定访问令牌。已有 API Key 仍可用于手动拉取模型。</p>}
        {error && <div role="alert" className="rounded-lg bg-dangerSoft px-4 py-3 text-[13px] text-danger whitespace-pre-wrap break-words">{error}</div>}
        {notice && <div role="status" className="rounded-lg bg-successSoft px-4 py-3 text-[13px] text-success">{notice}</div>}
        {loading && <div className="py-6 text-center text-[13px] text-textMuted">正在读取上游账号信息…</div>}

        <section className="space-y-3" aria-label="平台账号信息">
          <h3 className="text-[15px] font-semibold text-textPrimary">平台账号</h3>
          {details?.infoError && <p className="text-[13px] text-warning">{details.infoError}</p>}
          <dl className="grid grid-cols-2 gap-4 rounded-xl border border-border bg-background p-4 sm:grid-cols-4 text-[13px]">
            <div><dt className="text-textMuted">用户名</dt><dd className="mt-1 break-words text-textPrimary">{info?.userInfo?.display_name || info?.userInfo?.username || account.username || '—'}</dd></div>
            <div><dt className="text-textMuted">邮箱</dt><dd className="mt-1 break-all text-textPrimary">{info?.userInfo?.email || '—'}</dd></div>
            <div><dt className="text-textMuted">当前用户组</dt><dd className="mt-1 text-textPrimary">{info?.currentGroup || (isSub2 ? '由 API Key 分组决定' : '上游未提供')}</dd></div>
            <div><dt className="text-textMuted">余额</dt><dd className="mt-1 font-mono text-textPrimary">{info?.balance ? `$${info.balance.balance.toFixed(4)}` : '—'}</dd></div>
          </dl>
          <div className="flex flex-wrap items-center gap-2 text-[12px]">
            <span className="text-textMuted">可用分组</span>
            {groups.map(item => <span key={item.id} title={`分组 ID：${item.id}`} className="rounded-md bg-primary/10 px-2 py-1 text-primary">{item.name}</span>)}
            {!loading && groups.length === 0 && <span className="text-textMuted">暂无可用分组</span>}
          </div>
          {info?.groupsError && <p className="text-[13px] text-warning">{info.groupsError}</p>}
        </section>

        <section className="space-y-3" aria-label="API Key 管理">
          <h3 className="flex items-center gap-2 text-[15px] font-semibold text-textPrimary"><Key size={16} /> API Key <span className="text-[12px] font-normal text-textMuted">{tokens.length} 个</span></h3>
          <form className="grid items-end gap-3 rounded-xl border border-border p-4 sm:grid-cols-[1fr_1fr_auto]" onSubmit={event => { event.preventDefault(); handleCreate(); }}>
            <label className="text-[12px] text-textSecondary">名称
              <input className={`${inputClass} mt-1`} value={name} onChange={event => setName(event.target.value)} placeholder="例如：日常调用" maxLength={50} required disabled={busy || needsSession} />
            </label>
            <label className="text-[12px] text-textSecondary">分组
              <select className={`${inputClass} mt-1`} value={group} onChange={event => setGroup(event.target.value)} disabled={busy || needsSession}>
                <option value="">{isSub2 ? '不绑定分组' : '使用账号默认组'}</option>
                {groups.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
              </select>
            </label>
            <button type="submit" className={`${buttonClass} bg-primary text-white hover:bg-primaryHover`} disabled={busy || needsSession || !name.trim()}><Plus size={14} />{action === 'create' ? '创建中…' : '创建 Key'}</button>
          </form>
          {details?.tokensError ? <p className="text-[13px] text-warning">{details.tokensError}</p> : (
            <div className="overflow-x-auto rounded-xl border border-border">
              <table className="data-table min-w-[620px]">
                <thead><tr><th>名称 / ID</th><th>分组</th><th>状态</th><th>密钥</th><th>操作</th></tr></thead>
                <tbody>
                  {tokens.map(token => <tr key={token.id || token.name}>
                    <td><div className="font-medium text-textPrimary">{token.name}</div><div className="mt-1 text-[11px] text-textMuted">#{token.id || '未知'}</div></td>
                    <td>{groups.find(item => item.id === token.tokenGroup)?.name || token.tokenGroup || '默认'}</td>
                    <td><span className={token.enabled ? 'text-success' : 'text-textMuted'}>{token.enabled ? '可用' : '已停用'}</span></td>
                    <td className="max-w-[260px]"><code className="select-all break-all text-[12px]">{visible[token.id] ? keys[token.id] : '••••••••••••••••'}</code></td>
                    <td><div className="flex items-center gap-1">
                      <button type="button" className={buttonClass} title={visible[token.id] ? '隐藏完整 API Key' : '显示完整 API Key'} aria-label={visible[token.id] ? '隐藏完整 API Key' : '显示完整 API Key'} disabled={busy || !token.canReveal} onClick={() => handleReveal(token)}>{visible[token.id] ? <EyeOff size={14} /> : <Eye size={14} />}</button>
                      <button type="button" className={buttonClass} title="复制 API Key" aria-label="复制 API Key" disabled={busy || !token.canReveal} onClick={() => handleCopy(token)}><Copy size={14} /></button>
                      <button type="button" className={`${buttonClass} text-danger`} title="删除上游 API Key" aria-label="删除上游 API Key" disabled={busy || !token.id} onClick={() => handleDelete(token)}><Trash2 size={14} /></button>
                    </div></td>
                  </tr>)}
                  {!loading && tokens.length === 0 && <tr><td colSpan={5} className="text-center text-textMuted">暂无 API Key，可在上方创建</td></tr>}
                </tbody>
              </table>
            </div>
          )}
        </section>

        <section className="space-y-3" aria-label="手动拉取模型">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h3 className="text-[15px] font-semibold text-textPrimary">模型 <span className="text-[12px] font-normal text-textMuted">{models.length} 个</span></h3>
            <div className="flex flex-wrap items-center gap-2">
              <select aria-label="选择用于拉取模型的 API Key" className={`${inputClass} !w-auto max-w-[240px]`} value={modelTokenId} disabled={busy} onChange={event => setModelTokenId(event.target.value)}>
                <option value="">默认 API Key / 当前会话</option>
                {tokens.filter(token => token.enabled && token.id).map(token => <option key={token.id} value={token.id}>{token.name} · {groups.find(item => item.id === token.tokenGroup)?.name || token.tokenGroup || '默认组'}</option>)}
              </select>
              <button type="button" className={buttonClass} disabled={busy} onClick={handleSyncModels}><RefreshCw size={14} className={action === 'models' ? 'animate-spin' : ''} />{action === 'models' ? '拉取中…' : '手动拉取模型'}</button>
            </div>
          </div>
          {details?.modelsAt && <p className="text-[12px] text-textMuted">上次拉取：{new Date(details.modelsAt).toLocaleString('zh-CN')}</p>}
          {models.length > 0 && <input aria-label="搜索模型" className={inputClass} value={modelQuery} onChange={event => setModelQuery(event.target.value)} placeholder="搜索模型名称" />}
          <div className="flex max-h-[220px] flex-wrap gap-2 overflow-y-auto rounded-xl border border-border bg-background p-4">
            {filteredModels.map(model => <code key={model} className="rounded-md border border-border bg-surface px-2 py-1 text-[12px] text-textSecondary break-all">{model}</code>)}
            {filteredModels.length === 0 && <p className="text-[13px] text-textMuted">{models.length ? '没有匹配的模型' : '点击“手动拉取模型”读取可用模型'}</p>}
          </div>
        </section>
      </div>
    </Modal>
  );
}
