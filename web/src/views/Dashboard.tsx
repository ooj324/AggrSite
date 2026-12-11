import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import {
  ArrowDownLeft, ArrowRight, ArrowUpRight, CalendarCheck, Check, CheckCircle2,
  ChevronRight, CircleAlert, Clock3, Globe2, History, Layers3, RefreshCw,
  ShieldCheck, Users, Wallet, Zap,
} from 'lucide-react';
import { api } from '../api';
import type { Account, CheckinLog, Event, SchedulerStatus, Site } from '../api';
import { EmptyState, PageHeader, StatusBadge } from '../components/ui';
import { useAlert } from '../components/AlertProvider';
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
const chartColors = ['#25836a', '#8dbba0', '#d1dfa7', '#e6bd74', '#a2b6c1'];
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
    setError(failed.length ? `部分数据未能更新（${failed.length} 项），请稍后重试。` : '');
    if (eventsResult.status === 'fulfilled' || checkinsResult.status === 'fulfilled') {
      const events = eventsResult.status === 'fulfilled' ? (eventsResult.value as unknown as { items: Event[] }).items || [] : [];
      const logs = checkinsResult.status === 'fulfilled' ? (checkinsResult.value as unknown as { items: CheckinLog[] }).items || [] : [];
      setActivity([
        ...events.map(event => ({ id: `event-${event.id}`, title: event.title, message: event.message, level: event.level, date: event.created_at })),
        ...logs.map(log => ({ id: `checkin-${log.id}`, title: `${log.account_username || `账户 #${log.account_id}`} · ${log.status === 'success' ? '签到成功' : log.status === 'failed' ? '签到失败' : '签到已跳过'}`, message: [log.site_name, log.reward ? `奖励 ${log.reward}` : log.message].filter(Boolean).join(' · '), level: log.status === 'failed' ? 'error' : log.status === 'skipped' ? 'warning' : 'info', date: log.created_at })),
      ].sort((a, b) => new Date(b.date).getTime() - new Date(a.date).getTime()).slice(0, 5));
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
  const sortedBalances = [...(sites || [])].map(site => ({ name: site.name, amount: Math.max(0, site.total_balance || 0) })).filter(site => site.amount > 0).sort((a, b) => b.amount - a.amount);
  const distribution = sortedBalances.slice(0, 4);
  if (sortedBalances.length > 4) distribution.push({ name: '其他站点', amount: sortedBalances.slice(4).reduce((sum, site) => sum + site.amount, 0) });
  const distributionTotal = sortedBalances.reduce((sum, site) => sum + site.amount, 0);
  let chartOffset = 0;
  const chartGradient = distributionTotal > 0 ? `conic-gradient(${distribution.map((site, index) => {
    const start = chartOffset;
    chartOffset += site.amount / distributionTotal * 100;
    return `${chartColors[index]} ${start}% ${chartOffset}%`;
  }).join(', ')})` : 'rgb(var(--color-border-light))';

  return (
    <div className="animate-fade-in">
      <PageHeader eyebrow="WORKSPACE OVERVIEW" title="工作空间总览" description="每个站点，每个账户，所有动态尽在掌握。" actions={
        <>
          {!loading && <span className="overview-status"><i className={status?.running ? '' : 'is-stopped'} />{status ? status.running ? '调度器运行中' : '调度器已暂停' : '状态未获取'}</span>}
          <button className="btn btn-secondary" disabled={!!action || refreshing} onClick={() => void runAction('balance')}><RefreshCw size={14} className={action === 'balance' ? 'animate-spin' : ''} />{action === 'balance' ? '刷新中…' : '刷新余额'}</button>
          <button className="btn btn-primary" disabled={!!action || loading || stats?.accounts === 0} onClick={() => void runAction('checkin')}><CalendarCheck size={14} />{action === 'checkin' ? '签到中…' : '一键签到'}</button>
        </>
      } />
      {error && <div className="load-error" role="alert"><span>{error}</span><button className="btn-link" disabled={refreshing} onClick={() => void loadData()}><RefreshCw size={13} className={refreshing ? 'animate-spin' : ''} />重新加载</button></div>}
      {loading ? <div className="dashboard-skeleton" role="status" aria-label="正在加载工作空间">{Array.from({ length: 8 }, (_, index) => <div key={index} className="animate-pulse" />)}</div> : <>
        <div className="metrics-grid">
          <div className="metric-card metric-card-featured">
            <div className="metric-label">可用总余额<Wallet size={17} strokeWidth={1.5} /></div>
            <div className="metric-value"><small>$</small>{stats ? money(stats.total_balance) : '—'}</div>
            <div className="metric-note"><span>USD</span>所有未归档账户的可用余额</div>
          </div>
          <div className="metric-card">
            <div className="metric-label">累计消耗<ArrowUpRight size={17} strokeWidth={1.5} /></div>
            <div className="metric-value"><small>$</small>{stats ? money(stats.total_used) : '—'}</div>
            <div className="metric-note"><History size={11} />账户历史累计使用金额</div>
          </div>
          <div className="metric-card">
            <div className="metric-label">已连接账户<Users size={17} strokeWidth={1.5} /></div>
            <div className="metric-value">{stats?.accounts ?? '—'}<span>个</span></div>
            <div className="metric-note"><Globe2 size={11} />覆盖 {stats?.sites ?? '—'} 个 API 站点<Link to="/accounts" className="ml-auto text-primary" aria-label="查看所有账户"><ArrowUpRight size={13} /></Link></div>
          </div>
          <div className="metric-card">
            <div className="metric-label">今日签到成功率<CalendarCheck size={17} strokeWidth={1.5} /></div>
            <div className="metric-value">{stats && stats.checkins_today > 0 ? Math.round(stats.checkin_rate) : '—'}<span>%</span></div>
            <div className="metric-note">{stats ? <><span className="text-success">{stats.checkins_success} 次成功</span><span> / {stats.checkins_today} 次执行</span></> : '签到统计暂不可用'}<Link to="/logs" className="ml-auto text-primary" aria-label="查看签到日志"><ArrowUpRight size={13} /></Link></div>
          </div>
        </div>
        {stats?.sites === 0 && <div className="getting-started"><div><h3>从连接第一个站点开始</h3><p>添加 API 平台后，即可管理账户、查看余额并开启自动签到。</p></div><Link to="/sites?create=1" className="btn btn-primary"><Globe2 size={15} />添加第一个站点<ArrowRight size={14} /></Link></div>}
        <div className="overview-main-grid">
          <section className="panel" aria-label="站点余额分布">
            <div className="panel-heading"><div><h2 className="panel-title">站点余额分布</h2><p className="panel-subtitle">各站点可用余额占比</p></div><Link to="/sites" className="btn-link">管理站点<ArrowUpRight size={13} /></Link></div>
            {sites === null ? <EmptyState icon={CircleAlert} title="站点数据暂不可用" description="请重新加载以查看各站点余额。" /> : distributionTotal === 0 ? <EmptyState icon={Wallet} title="还没有可展示的余额" description="连接账户并刷新余额后，您可以在这里查看资金分布。" action={<Link to="/accounts" className="btn-link">管理账户<ArrowRight size={13} /></Link>} /> : <div className="balance-distribution">
              <div className="balance-donut" style={{ background: chartGradient }} role="img" aria-label={`站点正余额合计 $${money(distributionTotal)}`}><div className="donut-center"><span>站点余额合计</span><strong className="money">${money(distributionTotal)}</strong><small>{sortedBalances.length} 个站点持有余额</small></div></div>
              <div className="balance-legend">{distribution.map((site, index) => <div className="legend-row" key={site.name}><span className="legend-dot" style={{ background: chartColors[index] }} /><span className="legend-name" title={site.name}>{site.name}</span><span className="legend-amount">${money(site.amount)}<small>{Math.round(site.amount / distributionTotal * 100)}%</small></span></div>)}</div>
            </div>}
            <div className="table-footer"><span className="flex items-center gap-1.5"><Layers3 size={12} />已接入 {stats?.sites ?? '—'} 个站点</span><span>按最近同步的余额统计</span></div>
          </section>
          <section className="panel" aria-label="账户健康状态">
            <div className="panel-heading"><div><h2 className="panel-title">账户健康</h2><p className="panel-subtitle">及时发现需要处理的连接</p></div><Link to="/accounts" className="btn-link" aria-label="查看账户健康详情"><ArrowUpRight size={15} /></Link></div>
            <div className="health-body">
              <div className="health-headline"><div><strong>{accounts ? healthy : '—'}<span> / {accounts ? healthTotal : '—'}</span></strong><span>正常账户</span></div><ShieldCheck size={27} strokeWidth={1.4} className="text-primary/60" /></div>
              <div className="health-bar" aria-hidden="true">{healthy > 0 && <span style={{ flex: healthy, background: '#3e9e76' }} />}{attention > 0 && <span style={{ flex: attention, background: '#e5bc70' }} />}{disabled > 0 && <span style={{ flex: disabled, background: '#bdc8c0' }} />}</div>
              <div className="health-legend"><span><i style={{ background: '#3e9e76' }} />正常 {healthy}</span><span><i style={{ background: '#e5bc70' }} />需关注 {attention}</span><span><i style={{ background: '#bdc8c0' }} />已禁用 {disabled}</span></div>
              <div className="health-note">{attention > 0 || accounts === null ? <CircleAlert size={17} /> : <CheckCircle2 size={17} />}<div><strong>{accounts === null ? '账户状态暂不可用' : attention > 0 ? `${attention} 个账户需要您的关注` : healthTotal === 0 ? '准备好连接您的账户' : healthy > 0 ? '账户连接状态良好' : '账户目前均已禁用'}</strong><p>{accounts === null ? '请重新加载获取最新账户状态。' : attention > 0 ? '检查访问令牌或查看账户详情，恢复正常连接。' : healthTotal === 0 ? '支持登录、访问令牌与 API Key 多种接入方式。' : '账户状态由最近一次运行结果更新。'}</p>{attention > 0 && <Link to="/accounts?status=attention" className="btn-link mt-2">查看待处理账户<ChevronRight size={12} /></Link>}</div></div>
            </div>
          </section>
        </div>
        <div className="overview-bottom-grid">
          <section className="panel" aria-label="最近活动">
            <div className="panel-heading"><h2 className="panel-title">最近活动<span className="panel-caption ml-1">ACTIVITY</span></h2><Link to="/logs" className="btn-link">全部日志<ArrowUpRight size={13} /></Link></div>
            {activity?.length ? <div className="activity-list">{activity.map(item => <div className="activity-row" key={item.id}><span className={`activity-icon ${item.level === 'error' ? 'is-danger' : item.level === 'warning' ? 'is-warning' : ''}`}>{item.level === 'error' ? <CircleAlert size={15} /> : item.level === 'warning' ? <Clock3 size={15} /> : <Check size={15} />}</span><div className="activity-content"><strong title={item.title}>{item.title}</strong><p title={item.message}>{item.message || '任务状态已更新'}</p></div><time className="activity-time" dateTime={item.date}>{validDate(item.date) ? new Date(item.date).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' }) : '—'}</time></div>)}</div> : <EmptyState icon={History} title={activity ? '工作空间，静待新动态' : '活动暂不可用'} description={activity ? '签到记录和系统事件将在这里按时间呈现。' : '请重新加载以获取最近活动。'} />}
          </section>
          <section className="panel" aria-label="自动化任务">
            <div className="panel-heading"><h2 className="panel-title">自动化任务</h2><Link to="/settings" className="btn-link">配置<ArrowUpRight size={13} /></Link></div>
            <div className="scheduler-list">
              <div className="scheduler-row"><span className="scheduler-icon"><CalendarCheck size={17} strokeWidth={1.6} /></span><div className="scheduler-detail"><strong>自动签到</strong><p>下次触发 · {nextRun(status?.next_checkin)}</p>{(status?.pending_checkins ?? 0) > 0 && <p>{status!.pending_checkins} 个签到待执行</p>}</div><StatusBadge tone={status?.running && status.checkin_cron ? 'success' : 'neutral'}>{status?.running && status.checkin_cron ? '已开启' : '未开启'}</StatusBadge></div>
              <div className="scheduler-row"><span className="scheduler-icon"><ArrowDownLeft size={17} strokeWidth={1.6} /></span><div className="scheduler-detail"><strong>余额自动同步</strong><p>下次同步 · {nextRun(status?.next_balance_refresh)}</p></div><StatusBadge tone={status?.running && status.balance_refresh_cron ? 'success' : 'neutral'}>{status?.running && status.balance_refresh_cron ? '已开启' : '未开启'}</StatusBadge></div>
              <div className="scheduler-row"><span className="scheduler-icon"><Zap size={17} strokeWidth={1.6} /></span><div className="scheduler-detail"><strong>会话自动续期</strong><p>每 {status?.managed_refresh_interval_seconds ?? 300} 秒检查一次</p></div><StatusBadge tone={status?.managed_refresh_running ? 'success' : 'neutral'}>{status?.managed_refresh_running ? '运行中' : '未运行'}</StatusBadge></div>
            </div>
            <div className="table-footer"><span className="flex items-center gap-1.5"><Clock3 size={12} />计划时区 · {status?.timezone || '服务器本地'}</span><Link to="/settings" className="text-primary">管理任务<ChevronRight size={11} className="ml-1 inline" /></Link></div>
          </section>
        </div>
      </>}
    </div>
  );
}
