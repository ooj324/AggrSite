import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, CalendarCheck, RefreshCw } from 'lucide-react';
import { api } from '../api';
import type { Account, CheckinLog, Event, SchedulerStatus, Site } from '../api';
import { PageHeader, StatusBadge } from '../components/ui';
import { useAlert } from '../components/AlertContext';
import { extractErrorMessage } from '../utils';

interface DashboardStats {
  sites: number;
  accounts: number;
  total_balance: number;
  total_used: number;
  checkins_today: number;
  checkins_success: number;
  checkin_rate: number;
}
interface ActivityItem { id: string; title: string; message: string; level: string; date: string }

const money = (amount: number) => amount.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const validDate = (value?: string) => value && Number.isFinite(new Date(value).getTime()) && new Date(value).getFullYear() > 2000;
const nextRun = (value?: string) => validDate(value) ? new Date(value!).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '未安排';

export default function Dashboard() {
  const { showAlert } = useAlert();
  const [status, setStatus] = useState<SchedulerStatus | null>(null);
  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [sites, setSites] = useState<Site[] | null>(null);
  const [accounts, setAccounts] = useState<Account[] | null>(null);
  const [activity, setActivity] = useState<ActivityItem[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState('');
  const [action, setAction] = useState<'checkin' | 'balance' | null>(null);

  const loadData = useCallback(async () => {
    setRefreshing(true);
    const results = await Promise.allSettled([
      api.get('/api/scheduler/status'),
      api.get('/api/stats/dashboard'),
      api.get('/api/sites'),
      api.get('/api/accounts'),
      api.get('/api/events?limit=4&offset=0'),
      api.get('/api/checkin/logs?limit=4&offset=0'),
    ]);
    const [schedulerResult, statsResult, sitesResult, accountsResult, eventsResult, checkinsResult] = results;
    if (schedulerResult.status === 'fulfilled') setStatus(schedulerResult.value as unknown as SchedulerStatus);
    if (statsResult.status === 'fulfilled') setStats(statsResult.value as unknown as DashboardStats);
    if (sitesResult.status === 'fulfilled') setSites((sitesResult.value as unknown as Site[]) || []);
    if (accountsResult.status === 'fulfilled') setAccounts((accountsResult.value as unknown as Account[]) || []);
    const failed = results.filter(result => result.status === 'rejected');
    setError(failed.length ? `部分数据未能更新（${failed.length} 项）。` : '');
    if (eventsResult.status === 'fulfilled' || checkinsResult.status === 'fulfilled') {
      const events = eventsResult.status === 'fulfilled' ? (eventsResult.value as unknown as { items: Event[] }).items || [] : [];
      const logs = checkinsResult.status === 'fulfilled' ? (checkinsResult.value as unknown as { items: CheckinLog[] }).items || [] : [];
      setActivity([
        ...events.map(event => ({ id: `event-${event.id}`, title: event.title, message: event.message, level: event.level, date: event.created_at })),
        ...logs.map(log => ({ id: `checkin-${log.id}`, title: `${log.account_username || `账户 #${log.account_id}`} · ${log.status === 'success' ? '签到成功' : log.status === 'failed' ? '签到失败' : '签到跳过'}`, message: [log.site_name, log.reward ? `奖励 ${log.reward}` : log.message].filter(Boolean).join(' · '), level: log.status === 'failed' ? 'error' : log.status === 'skipped' ? 'warning' : 'info', date: log.created_at })),
      ].sort((a, b) => new Date(b.date).getTime() - new Date(a.date).getTime()).slice(0, 6));
    }
    setLoading(false);
    setRefreshing(false);
  }, []);

  useEffect(() => { void loadData(); }, [loadData]);

  const runAction = async (type: 'checkin' | 'balance') => {
    if (action || !window.confirm(type === 'checkin' ? '现在执行所有已启用账户的签到任务？' : '现在刷新所有账户的余额？')) return;
    setAction(type);
    try {
      await api.post(type === 'checkin' ? '/api/checkin/all' : '/api/balance/refresh/all');
      showAlert(type === 'checkin' ? '批量签到执行完成。' : '所有账户余额已刷新。');
      await loadData();
    } catch (err) {
      showAlert(`操作失败：${extractErrorMessage(err)}`);
    } finally {
      setAction(null);
    }
  };

  const visibleAccounts = accounts?.filter(account => account.display?.state !== 'archived') || [];
  const healthy = visibleAccounts.filter(account => account.display?.state === 'healthy').length;
  const attention = visibleAccounts.filter(account => ['degraded', 'abnormal'].includes(account.display?.state || 'abnormal')).length;
  const disabled = visibleAccounts.filter(account => account.display?.state === 'disabled').length;
  const healthTotal = visibleAccounts.length;
  const balances = [...(sites || [])].map(site => ({ name: site.name, amount: Math.max(0, site.total_balance || 0) })).filter(site => site.amount > 0).sort((a, b) => b.amount - a.amount);
  const balanceTotal = balances.reduce((sum, site) => sum + site.amount, 0);
  const maxBalance = balances[0]?.amount || 1;

  return (
    <div className="animate-fade-in">
      <PageHeader title="总览" actions={
        <>
          <span className="text-[10px] text-textMuted">{status ? (status.running ? '调度器运行中' : '调度器已暂停') : '状态未知'}</span>
          <button className="btn btn-secondary" disabled={!!action || refreshing} onClick={() => void runAction('balance')}><RefreshCw size={13} className={action === 'balance' ? 'animate-spin' : ''} />刷新余额</button>
          <button className="btn btn-primary" disabled={!!action || loading || !stats?.accounts} onClick={() => void runAction('checkin')}><CalendarCheck size={13} />{action === 'checkin' ? '签到中…' : '一键签到'}</button>
        </>
      } />
      {error && <div className="load-error" role="alert"><span>{error}</span><button className="btn-link" disabled={refreshing} onClick={() => void loadData()}>重新加载</button></div>}

      {loading ? <div className="dashboard-skeleton" role="status" aria-label="正在加载">{Array.from({ length: 6 }, (_, index) => <div key={index} className="animate-pulse" />)}</div> : <>
        <div className="metrics-grid">
          <div className="metric-card">
            <div className="metric-label">可用余额</div>
            <div className="metric-value">${stats ? money(stats.total_balance) : '—'}</div>
            <div className="metric-note">未归档账户合计</div>
          </div>
          <div className="metric-card">
            <div className="metric-label">累计消耗</div>
            <div className="metric-value">${stats ? money(stats.total_used) : '—'}</div>
            <div className="metric-note">历史累计使用</div>
          </div>
          <div className="metric-card">
            <div className="metric-label">账户 / 站点</div>
            <div className="metric-value">{stats?.accounts ?? '—'}<span>/ {stats?.sites ?? '—'}</span></div>
            <div className="metric-note">已连接数量</div>
          </div>
          <div className="metric-card">
            <div className="metric-label">今日签到</div>
            <div className="metric-value">{stats && stats.checkins_today > 0 ? Math.round(stats.checkin_rate) : '—'}<span>%</span></div>
            <div className="metric-note">{stats ? `${stats.checkins_success} 成功 / ${stats.checkins_today} 执行` : '统计不可用'}</div>
          </div>
        </div>

        {stats && stats.sites === 0 && <div className="getting-started"><div><h3>还没有站点</h3><p>添加 API 平台后即可管理账户与余额。</p></div><Link to="/sites?create=1" className="btn btn-primary btn-sm">添加站点<ArrowRight size={12} /></Link></div>}

        <div className="overview-grid">
          <div className="flex min-w-0 flex-col gap-3">
          <section className="panel" aria-label="站点余额">
            <div className="panel-heading"><h2 className="panel-title">站点余额</h2><Link to="/sites" className="btn-link">站点管理</Link></div>
            {balances.length > 0 ? <table className="data-table">
              <thead><tr><th>站点</th><th className="w-2/5">占比</th><th className="w-24 text-right">余额</th></tr></thead>
              <tbody>{balances.slice(0, 8).map(site => <tr key={site.name}>
                <td className="truncate">{site.name}</td>
                <td><div className="flex items-center gap-2"><div className="h-1.5 flex-1 overflow-hidden rounded-full bg-borderLight"><div className="h-full rounded-full bg-primary/60" style={{ width: `${Math.max(2, site.amount / maxBalance * 100)}%` }} /></div><span className="w-9 shrink-0 text-right text-[10px] text-textMuted">{Math.round(site.amount / balanceTotal * 100)}%</span></div></td>
                <td className="money text-right font-medium">${money(site.amount)}</td>
              </tr>)}</tbody>
            </table> : <div className="empty-state !py-6"><p>{sites === null ? '站点数据不可用。' : '刷新账户余额后显示。'}</p></div>}
            <div className="table-footer"><span>共 {balances.length} 个站点有余额</span><span className="money">合计 ${money(balanceTotal)}</span></div>
          </section>
          <section className="panel" aria-label="最近活动">
            <div className="panel-heading"><h2 className="panel-title">最近活动</h2><Link to="/logs" className="btn-link">全部日志</Link></div>
            {activity?.length ? <table className="data-table">
              <thead><tr><th className="w-28">时间</th><th className="w-16">级别</th><th>内容</th></tr></thead>
              <tbody>{activity.map(item => <tr key={item.id}>
                <td className="whitespace-nowrap font-mono text-[10px] text-textMuted">{validDate(item.date) ? new Date(item.date).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '—'}</td>
                <td><StatusBadge tone={item.level === 'error' ? 'danger' : item.level === 'warning' ? 'warning' : 'neutral'} dot={false}>{item.level === 'error' ? '错误' : item.level === 'warning' ? '警告' : '信息'}</StatusBadge></td>
                <td><div className="truncate text-textPrimary" title={item.title}>{item.title}</div>{item.message && <div className="truncate text-[10px] text-textMuted" title={item.message}>{item.message}</div>}</td>
              </tr>)}</tbody>
            </table> : <div className="empty-state !py-6"><p>{activity ? '签到与系统事件会显示在这里。' : '活动数据不可用。'}</p></div>}
          </section>
          </div>

          <section className="panel" aria-label="账户状态">
            <div className="panel-heading"><h2 className="panel-title">账户状态</h2><Link to="/accounts" className="btn-link">账户管理</Link></div>
            <div className="health-body">
              <dl className="m-0 grid grid-cols-2 gap-3">
                <div><dt className="text-[10px] text-textMuted">正常</dt><dd className="m-0 mt-0.5 text-[17px] font-semibold text-success">{accounts ? healthy : '—'}</dd></div>
                <div><dt className="text-[10px] text-textMuted">需关注</dt><dd className="m-0 mt-0.5 text-[17px] font-semibold text-warning">{accounts ? attention : '—'}</dd></div>
                <div><dt className="text-[10px] text-textMuted">已禁用</dt><dd className="m-0 mt-0.5 text-[17px] font-semibold text-textMuted">{accounts ? disabled : '—'}</dd></div>
                <div><dt className="text-[10px] text-textMuted">总数</dt><dd className="m-0 mt-0.5 text-[17px] font-semibold">{accounts ? healthTotal : '—'}</dd></div>
              </dl>
              <div className="health-bar" aria-hidden="true">{healthy > 0 && <span style={{ flex: healthy, background: '#3e9e76' }} />}{attention > 0 && <span style={{ flex: attention, background: '#e5bc70' }} />}{disabled > 0 && <span style={{ flex: disabled, background: '#bdc8c0' }} />}</div>
              {attention > 0 && <Link to="/accounts?status=attention" className="mt-2 inline-block text-[10px] text-warning hover:underline">{attention} 个账户需要处理</Link>}
            </div>
            <div className="panel-heading border-t border-borderLight"><h2 className="panel-title">自动化任务</h2><Link to="/settings" className="btn-link">配置</Link></div>
            <div className="scheduler-list">
              <div className="scheduler-row"><div className="scheduler-detail"><strong>自动签到</strong><p>下次 {nextRun(status?.next_checkin)}</p></div><StatusBadge tone={status?.running && status.checkin_cron ? 'success' : 'neutral'}>{status?.running && status.checkin_cron ? '已开启' : '未开启'}</StatusBadge></div>
              <div className="scheduler-row"><div className="scheduler-detail"><strong>余额同步</strong><p>下次 {nextRun(status?.next_balance_refresh)}</p></div><StatusBadge tone={status?.running && status.balance_refresh_cron ? 'success' : 'neutral'}>{status?.running && status.balance_refresh_cron ? '已开启' : '未开启'}</StatusBadge></div>
              <div className="scheduler-row"><div className="scheduler-detail"><strong>会话续期</strong><p>每 {status?.managed_refresh_interval_seconds ?? 300} 秒</p></div><StatusBadge tone={status?.managed_refresh_running ? 'success' : 'neutral'}>{status?.managed_refresh_running ? '运行中' : '未运行'}</StatusBadge></div>
            </div>
          </section>
        </div>

      </>}
    </div>
  );
}
