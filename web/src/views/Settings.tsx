import { useCallback, useEffect, useState } from 'react';
import { api } from '../api';
import type { SchedulerStatus } from '../api';
import { getAuthToken } from '../utils';
import { RefreshCw, Save, ShieldCheck, Play, Database, Download, Upload, Clock3, Settings as SettingsIcon } from 'lucide-react';
import { PageHeader, StatusBadge } from '../components/ui';
import { useAlert } from '../components/AlertContext';

const inputClass = 'form-input font-mono';
const labelClass = 'field-label mb-1';

export default function Settings() {
  const { showAlert } = useAlert();
  const [status, setStatus] = useState<SchedulerStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [testingTurnstile, setTestingTurnstile] = useState(false);

  const [formData, setFormData] = useState({
    CHECKIN_CRON: '',
    CHECKIN_WINDOW_START: '7',
    CHECKIN_WINDOW_END: '23',
    BALANCE_REFRESH_CRON: '',
    SYSTEM_PROXY_URL: '',
    TURNSTILE_PROVIDER: 'yescaptcha',
    TURNSTILE_API_KEY: '',
    TURNSTILE_API_URL: '',
    TURNSTILE_AUTO_SOLVE: 'true',
  });

  const loadData = useCallback(async () => {
    setLoading(true);
    try {
      const [schedRes, checkinSet, winStartSet, winEndSet, balanceSet, proxySet, tsProvider, tsKey, tsUrl, tsAuto] = await Promise.all([
        api.get('/api/scheduler/status'),
        api.get('/api/settings/checkin_cron').catch(() => ({ value: '' })),
        api.get('/api/settings/checkin_window_start').catch(() => ({ value: '' })),
        api.get('/api/settings/checkin_window_end').catch(() => ({ value: '' })),
        api.get('/api/settings/balance_refresh_cron').catch(() => ({ value: '' })),
        api.get('/api/settings/system_proxy_url').catch(() => ({ value: '' })),
        api.get('/api/settings/turnstile_solver_provider').catch(() => ({ value: 'yescaptcha' })),
        api.get('/api/settings/turnstile_solver_api_key').catch(() => ({ value: '' })),
        api.get('/api/settings/turnstile_solver_api_url').catch(() => ({ value: '' })),
        api.get('/api/settings/turnstile_auto_solve').catch(() => ({ value: 'true' })),
      ]);

      setStatus(schedRes as any);
      const statusData = schedRes as any;

      setFormData({
        CHECKIN_CRON: (checkinSet as any)?.value || statusData.checkin_cron || '',
        CHECKIN_WINDOW_START: (winStartSet as any)?.value || '7',
        CHECKIN_WINDOW_END: (winEndSet as any)?.value || '23',
        BALANCE_REFRESH_CRON: (balanceSet as any)?.value || statusData.balance_refresh_cron || '',
        SYSTEM_PROXY_URL: (proxySet as any)?.value || '',
        TURNSTILE_PROVIDER: (tsProvider as any)?.value || 'yescaptcha',
        TURNSTILE_API_KEY: (tsKey as any)?.value || '',
        TURNSTILE_API_URL: (tsUrl as any)?.value || '',
        TURNSTILE_AUTO_SOLVE: (tsAuto as any)?.value ?? 'true',
      });
    } catch (err: any) {
      showAlert(`加载失败: ${err}`);
    } finally {
      setLoading(false);
    }
  }, [showAlert]);

  useEffect(() => { void loadData(); }, [loadData]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      await Promise.all([
        api.put('/api/settings/checkin_cron', { value: formData.CHECKIN_CRON }),
        api.put('/api/settings/checkin_window_start', { value: formData.CHECKIN_WINDOW_START }),
        api.put('/api/settings/checkin_window_end', { value: formData.CHECKIN_WINDOW_END }),
        api.put('/api/settings/balance_refresh_cron', { value: formData.BALANCE_REFRESH_CRON }),
        api.put('/api/settings/system_proxy_url', { value: formData.SYSTEM_PROXY_URL }),
        api.put('/api/settings/turnstile_solver_provider', { value: formData.TURNSTILE_PROVIDER }),
        api.put('/api/settings/turnstile_solver_api_key', { value: formData.TURNSTILE_API_KEY }),
        api.put('/api/settings/turnstile_solver_api_url', { value: formData.TURNSTILE_API_URL }),
        api.put('/api/settings/turnstile_auto_solve', { value: formData.TURNSTILE_AUTO_SOLVE }),
      ]);
      showAlert('设置已保存，调度器已重载。');
      loadData();
    } catch (err: any) {
      showAlert(`保存设置时出错: ${err}`);
    } finally {
      setSaving(false);
    }
  };

  const handleTestTurnstile = async () => {
    setTestingTurnstile(true);
    try {
      const res: any = await api.post('/api/settings/turnstile-test', {
        provider: formData.TURNSTILE_PROVIDER,
        api_key: formData.TURNSTILE_API_KEY,
        api_url: formData.TURNSTILE_API_URL,
      });
      const urlInfo = res.tested_url ? `\n测试目标: ${res.tested_url}` : '';
      showAlert(`Turnstile 求解测试成功！\n求解器: ${formData.TURNSTILE_PROVIDER}${urlInfo}\nToken 长度: ${res.token_len} 字符`);
    } catch (err: any) {
      showAlert(`Turnstile 求解测试失败: ${err}`);
    } finally {
      setTestingTurnstile(false);
    }
  };

  if (loading) return <div className="flex justify-center p-10"><span className="button-spinner !h-6 !w-6 !border-primary/20 !border-t-primary" /></div>;

  return (
    <div className="animate-fade-in">
      <PageHeader title="系统设置" actions={<button type="submit" form="settings-form" disabled={saving} className="btn btn-primary">{saving ? <RefreshCw size={13} className="animate-spin" /> : <Save size={13} />}{saving ? '保存中…' : '保存设置'}</button>} />
      <form id="settings-form" onSubmit={handleSave} className="grid grid-cols-1 items-start gap-3 lg:grid-cols-2">
        <section className="panel" aria-label="系统与调度器配置">
          <div className="panel-heading"><h2 className="panel-title"><SettingsIcon size={14} className="text-primary" />调度器</h2><div className="flex items-center gap-2"><StatusBadge tone={status?.running ? 'success' : 'neutral'}>{status?.running ? '运行中' : '已暂停'}</StatusBadge><span className="text-[10px] text-textMuted">{status?.timezone || '本地时区'}</span></div></div>
          <div className="flex flex-col gap-3 p-3.5">
            <div>
              <label className={labelClass}>签到 Cron 表达式</label>
              <input type="text" className={inputClass} placeholder="0 8 * * *" value={formData.CHECKIN_CRON} onChange={e => setFormData({ ...formData, CHECKIN_CRON: e.target.value })} />
              <p className="field-hint">留空禁用。触发后各账号在下次触发前随机延迟执行。{status?.next_checkin && <span className="text-success"> 下次 {new Date(status.next_checkin).toLocaleString()}{status.pending_checkins ? ` · ${status.pending_checkins} 待执行` : ''}</span>}</p>
            </div>
            <div>
              <label className={labelClass}>签到时间窗口</label>
              <div className="flex items-center gap-1.5">
                <input type="number" min="0" max="23" className={`${inputClass} !w-16 text-center`} value={formData.CHECKIN_WINDOW_START} onChange={e => setFormData({ ...formData, CHECKIN_WINDOW_START: e.target.value })} />
                <span className="text-[11px] text-textMuted">:00 —</span>
                <input type="number" min="1" max="24" className={`${inputClass} !w-16 text-center`} value={formData.CHECKIN_WINDOW_END} onChange={e => setFormData({ ...formData, CHECKIN_WINDOW_END: e.target.value })} />
                <span className="text-[11px] text-textMuted">:00</span>
              </div>
              <p className="field-hint">超出窗口的随机延迟会被自动修正。</p>
            </div>
            <div>
              <label className={labelClass}>余额刷新 Cron 表达式</label>
              <input type="text" className={inputClass} placeholder="0 * * * *" value={formData.BALANCE_REFRESH_CRON} onChange={e => setFormData({ ...formData, BALANCE_REFRESH_CRON: e.target.value })} />
              <p className="field-hint">留空禁用。{status?.next_balance_refresh && <span className="text-success">下次 {new Date(status.next_balance_refresh).toLocaleString()}</span>}</p>
            </div>
            <div>
              <label className={labelClass}>系统代理 URL</label>
              <input type="text" className={inputClass} placeholder="http://127.0.0.1:7890" value={formData.SYSTEM_PROXY_URL} onChange={e => setFormData({ ...formData, SYSTEM_PROXY_URL: e.target.value })} />
              <p className="field-hint">全局 HTTP 代理，留空则使用环境变量。</p>
            </div>
            <div className="flex items-center justify-between gap-2 rounded-md border border-border bg-background px-2.5 py-2">
              <div className="flex items-center gap-1.5 text-[11px]"><Clock3 size={12} className="text-textMuted" />托管会话续期<span className="text-textMuted">每 {status?.managed_refresh_interval_seconds || 300}s / 提前 {status?.managed_refresh_lead_seconds || 600}s</span></div>
              <StatusBadge tone={status?.managed_refresh_running ? 'success' : 'danger'}>{status?.managed_refresh_running ? '运行中' : '已暂停'}</StatusBadge>
            </div>
          </div>
        </section>

        <section className="panel" aria-label="Turnstile 验证码求解器">
          <div className="panel-heading"><h2 className="panel-title"><ShieldCheck size={14} className="text-purple-500" />Turnstile 求解器</h2><label className="flex items-center gap-1.5 text-[10px] text-textSecondary"><input type="checkbox" checked={formData.TURNSTILE_AUTO_SOLVE === 'true' || formData.TURNSTILE_AUTO_SOLVE === '1'} onChange={e => setFormData({ ...formData, TURNSTILE_AUTO_SOLVE: e.target.checked ? 'true' : 'false' })} />自动处理签到验证</label></div>
          <div className="flex flex-col gap-3 p-3.5">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className={labelClass}>服务商</label>
                <select className="form-input" value={formData.TURNSTILE_PROVIDER} onChange={e => setFormData({ ...formData, TURNSTILE_PROVIDER: e.target.value })}>
                  <option value="yescaptcha">YesCaptcha</option>
                  <option value="capsolver">CapSolver</option>
                  <option value="2captcha">2Captcha</option>
                  <option value="custom">自定义 / 本地部署</option>
                </select>
              </div>
              <div>
                <label className={labelClass}>ClientKey</label>
                <input type="password" className={inputClass} placeholder="打码服务密钥" value={formData.TURNSTILE_API_KEY} onChange={e => setFormData({ ...formData, TURNSTILE_API_KEY: e.target.value })} />
              </div>
            </div>
            <div>
              <label className={labelClass}>自定义 API URL<span className="ml-1 font-normal text-textMuted">可选，多实例每行一个</span></label>
              <textarea
                rows={3}
                className={`${inputClass} resize-y`}
                placeholder={
                  formData.TURNSTILE_PROVIDER === 'capsolver' ? 'https://api.capsolver.com' :
                  formData.TURNSTILE_PROVIDER === '2captcha' ? 'https://api.2captcha.com' :
                  formData.TURNSTILE_PROVIDER === 'custom' ? 'http://solver-1:5000/solve\nhttp://solver-2:5000/solve' :
                  'https://api.yescaptcha.com'
                }
                value={formData.TURNSTILE_API_URL}
                onChange={e => setFormData({ ...formData, TURNSTILE_API_URL: e.target.value })}
              />
              <p className="field-hint">留空使用默认地址；多个地址失败后按顺序重试。</p>
            </div>
            <p className="field-hint">站点需在编辑弹窗中填写各自的 Turnstile SiteKey 才会启用求解。</p>
            <div>
              <button type="button" onClick={handleTestTurnstile} disabled={testingTurnstile || (!formData.TURNSTILE_API_KEY && formData.TURNSTILE_PROVIDER !== 'custom')} className="btn btn-secondary">
                {testingTurnstile ? <RefreshCw className="animate-spin" size={13} /> : <Play size={13} />}
                {testingTurnstile ? '正在测试…' : '测试连接'}
              </button>
            </div>
          </div>
        </section>

        <section className="panel lg:col-span-2" aria-label="数据管理">
          <div className="panel-heading"><h2 className="panel-title"><Database size={14} className="text-info" />数据管理</h2></div>
          <div className="flex flex-wrap items-center gap-3 p-3.5">
            <div className="flex items-center gap-2">
              <button type="button" onClick={() => {
                const url = api.defaults.baseURL ? api.defaults.baseURL + '/api/backup/export' : '/api/backup/export';
                const a = document.createElement('a');
                a.href = url + '?token=' + encodeURIComponent(getAuthToken());
                a.download = 'aggrsite-backup.json';
                a.click();
              }} className="btn btn-secondary"><Download size={13} />导出 JSON</button>
              <span className="text-[10px] text-textMuted">包含所有站点与账户</span>
            </div>
            <span className="hidden h-4 w-px bg-border sm:block" />
            <div className="flex items-center gap-2">
              <input type="file" id="backup-upload" className="hidden" accept=".json" onChange={async (e) => {
                const file = e.target.files?.[0];
                if (!file) return;
                const uploadData = new FormData();
                uploadData.append('file', file);
                setSaving(true);
                try {
                  const res = await api.post('/api/backup/import', uploadData, { headers: { 'Content-Type': 'multipart/form-data' } });
                  const data = res as any;
                  showAlert(`导入成功！\n站点: ${data.imported_sites}\n账户: ${data.imported_accounts}`);
                  loadData();
                } catch (err: any) {
                  showAlert('导入失败: ' + err);
                } finally {
                  setSaving(false);
                  e.target.value = '';
                }
              }} />
              <button type="button" onClick={() => document.getElementById('backup-upload')?.click()} disabled={saving} className="btn btn-secondary"><Upload size={13} />导入 JSON</button>
              <span className="text-[10px] text-textMuted">上传备份以恢复或迁移</span>
            </div>
          </div>
        </section>
      </form>
    </div>
  );
}
