import { useCallback, useEffect, useState } from 'react';
import { api } from '../api';
import type { CheckinLog, Event } from '../api';
import { CalendarCheck, ChevronLeft, ChevronRight, Info, RefreshCw } from 'lucide-react';
import { EmptyState, PageHeader, StatusBadge, TableSkeleton } from '../components/ui';
import { format } from 'date-fns';
import { useAlert } from '../components/AlertProvider';

type TimeFilter = 'today' | 'week' | 'all';
type PaginatedResult<T> = { items: T[]; total: number; limit: number; offset: number };
const pageSizeOptions = [25, 50, 100];

const getTimeParams = (range: TimeFilter) => {
  if (range === 'all') return {};
  const now = new Date();
  const end = new Date(now);
  const start = new Date(now);
  if (range === 'today') {
    start.setHours(0, 0, 0, 0);
    end.setHours(24, 0, 0, 0);
  } else start.setDate(start.getDate() - 7);
  return { start: start.toISOString(), end: end.toISOString() };
};

function buildQuery(params: Record<string, string | number | undefined>) {
  const query = new URLSearchParams();
  Object.entries(params).forEach(([key, value]) => {
    if (value === undefined || value === '' || value === 'all') return;
    query.set(key, String(value));
  });
  return query.toString();
}

function displayTime(value?: string) {
  if (!value || !Number.isFinite(new Date(value).getTime())) return '—';
  return format(new Date(value), 'MM/dd HH:mm:ss');
}

export default function Logs() {
  const { showAlert } = useAlert();
  const [logs, setLogs] = useState<CheckinLog[]>([]);
  const [events, setEvents] = useState<Event[]>([]);
  const [logTotal, setLogTotal] = useState(0);
  const [eventTotal, setEventTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [activeTab, setActiveTab] = useState<'checkin' | 'events'>('checkin');
  const [statusFilter, setStatusFilter] = useState<'all' | 'success' | 'failed' | 'skipped'>('all');
  const [eventLevelFilter, setEventLevelFilter] = useState<'all' | 'info' | 'warning' | 'error'>('all');
  const [timeFilter, setTimeFilter] = useState<TimeFilter>('today');
  const [pageSize, setPageSize] = useState(50);
  const [checkinPage, setCheckinPage] = useState(1);
  const [eventPage, setEventPage] = useState(1);
  const [runningAll, setRunningAll] = useState(false);

  const loadData = useCallback(async () => {
    setLoading(true);
    try {
      const timeParams = getTimeParams(timeFilter);
      const [logsResponse, eventsResponse] = await Promise.all([
        api.get(`/api/checkin/logs?${buildQuery({ limit: pageSize, offset: (checkinPage - 1) * pageSize, status: statusFilter, ...timeParams })}`),
        api.get(`/api/events?${buildQuery({ limit: pageSize, offset: (eventPage - 1) * pageSize, level: eventLevelFilter, ...timeParams })}`),
      ]);
      const logsPage = logsResponse as unknown as PaginatedResult<CheckinLog>;
      const eventsPage = eventsResponse as unknown as PaginatedResult<Event>;
      setLogs(logsPage.items || []);
      setLogTotal(logsPage.total || 0);
      setEvents(eventsPage.items || []);
      setEventTotal(eventsPage.total || 0);
    } catch (error) {
      console.error(error);
      showAlert(`加载失败：${error}`);
    } finally {
      setLoading(false);
    }
  }, [timeFilter, statusFilter, eventLevelFilter, pageSize, checkinPage, eventPage, showAlert]);
  useEffect(() => { void loadData(); }, [loadData]);

  const handleCheckinAll = async () => {
    if (!window.confirm('确定要运行所有账号的签到任务吗？')) return;
    setRunningAll(true);
    try {
      await api.post('/api/checkin/all');
      showAlert('批量签到执行完成。');
      await loadData();
    } catch (error) { showAlert(`签到执行失败：${error}`); }
    finally { setRunningAll(false); }
  };

  const activeTotal = activeTab === 'checkin' ? logTotal : eventTotal;
  const activePage = activeTab === 'checkin' ? checkinPage : eventPage;
  const totalPages = Math.max(1, Math.ceil(activeTotal / pageSize));
  const setActivePage = (page: number) => {
    const next = Math.min(Math.max(1, page), totalPages);
    if (activeTab === 'checkin') setCheckinPage(next);
    else setEventPage(next);
  };
  const selectClass = 'filter-select';

  return (
    <div className="animate-fade-in">
      <PageHeader eyebrow="WORKSPACE ACTIVITY" title="日志与事件" description="每一次签到、每一条系统动态，都有迹可循。" actions={<>
        <button onClick={() => void loadData()} disabled={loading || runningAll} className="btn btn-secondary"><RefreshCw size={14} className={loading ? 'animate-spin' : ''} />刷新记录</button>
        {activeTab === 'checkin' && <button onClick={() => void handleCheckinAll()} disabled={runningAll || loading} className="btn btn-primary">{runningAll ? <span className="button-spinner" /> : <CalendarCheck size={14} />}{runningAll ? '签到中…' : '运行所有签到'}</button>}
      </>} />
      <div className="table-toolbar">
        <div className="segmented-control" role="tablist" aria-label="日志类型">
          <button type="button" role="tab" aria-selected={activeTab === 'checkin'} onClick={() => setActiveTab('checkin')} className={activeTab === 'checkin' ? 'is-active' : ''}>签到日志 <span className="ml-1 font-mono">{logTotal}</span></button>
          <button type="button" role="tab" aria-selected={activeTab === 'events'} onClick={() => setActiveTab('events')} className={activeTab === 'events' ? 'is-active' : ''}>系统事件 <span className="ml-1 font-mono">{eventTotal}</span></button>
        </div>
        <div className="toolbar-filters">
          <select aria-label="筛选日志时间" className={selectClass} value={timeFilter} onChange={event => { setTimeFilter(event.target.value as TimeFilter); setCheckinPage(1); setEventPage(1); }}><option value="today">今天</option><option value="week">最近 7 天</option><option value="all">所有时间</option></select>
          {activeTab === 'checkin' ? <select aria-label="筛选签到状态" className={selectClass} value={statusFilter} onChange={event => { setStatusFilter(event.target.value as typeof statusFilter); setCheckinPage(1); }}><option value="all">所有状态</option><option value="success">成功</option><option value="failed">失败</option><option value="skipped">跳过</option></select> : <select aria-label="筛选事件级别" className={selectClass} value={eventLevelFilter} onChange={event => { setEventLevelFilter(event.target.value as typeof eventLevelFilter); setEventPage(1); }}><option value="all">所有级别</option><option value="info">信息</option><option value="warning">警告</option><option value="error">错误</option></select>}
          <select aria-label="每页日志数量" className={selectClass} value={pageSize} onChange={event => { setPageSize(Number(event.target.value)); setCheckinPage(1); setEventPage(1); }}>{pageSizeOptions.map(size => <option key={size} value={size}>每页 {size} 条</option>)}</select>
        </div>
      </div>
      <section className="panel" aria-label={activeTab === 'checkin' ? '签到记录' : '系统事件'}>
        {loading ? <TableSkeleton columns={activeTab === 'checkin' ? 6 : 5} /> : <>
          {activeTab === 'checkin' && logs.length > 0 && <div className="overflow-x-auto"><table className="data-table min-w-[840px]" aria-label="签到记录">
            <thead><tr><th>执行时间</th><th>账户 / 站点</th><th>结果</th><th>失败分类</th><th>执行消息</th></tr></thead>
            <tbody>{logs.map(log => <tr key={log.id}>
              <td className="whitespace-nowrap text-[11px] text-textSecondary">{displayTime(log.created_at)}</td>
              <td><div className="font-medium text-textPrimary">{log.account_username || `账户 #${log.account_id}`}</div><div className="mt-1 text-[10px] text-textMuted">{log.site_name || '—'}</div></td>
              <td>{log.status === 'success' ? <StatusBadge tone="success">成功</StatusBadge> : log.status === 'failed' ? <StatusBadge tone="danger">失败</StatusBadge> : <StatusBadge tone="neutral">跳过</StatusBadge>}</td>
              <td>{log.failureReason ? <StatusBadge tone="primary">{log.failureReason.title}</StatusBadge> : <span className="text-textMuted">—</span>}</td>
              <td className="max-w-[380px]"><span className="block overflow-hidden text-ellipsis whitespace-nowrap text-[11px] text-textSecondary" title={log.message || ''}>{log.reward && log.status === 'success' ? `奖励 ${log.reward} · ` : ''}{log.message || '—'}</span></td>
            </tr>)}</tbody>
          </table></div>}
          {activeTab === 'events' && events.length > 0 && <div className="overflow-x-auto"><table className="data-table min-w-[800px]" aria-label="系统事件">
            <thead><tr><th>发生时间</th><th>事件</th><th>级别</th><th>内容</th></tr></thead>
            <tbody>{events.map(event => <tr key={event.id}>
              <td className="whitespace-nowrap text-[11px] text-textSecondary">{displayTime(event.created_at)}</td>
              <td><div className="font-medium text-textPrimary">{event.title}</div><div className="mt-1 text-[10px] text-textMuted">{event.type}</div></td>
              <td><StatusBadge tone={event.level === 'error' ? 'danger' : event.level === 'warning' ? 'warning' : 'success'}>{event.level === 'error' ? '错误' : event.level === 'warning' ? '警告' : '信息'}</StatusBadge></td>
              <td className="max-w-[480px]"><span className="block overflow-hidden text-ellipsis whitespace-nowrap text-[11px] text-textSecondary" title={event.message || ''}>{event.message || '—'}</span></td>
            </tr>)}</tbody>
          </table></div>}
          {activeTab === 'checkin' && !logs.length && <EmptyState icon={CalendarCheck} title={timeFilter === 'today' ? '今日暂时没有签到记录' : '所选时间没有签到记录'} description="选择其他时间范围，或等待下一次自动签到任务。" action={timeFilter !== 'all' ? <button type="button" className="btn btn-secondary btn-sm" onClick={() => { setTimeFilter('all'); setCheckinPage(1); }}>查看全部签到记录</button> : undefined} />}
          {activeTab === 'events' && !events.length && <EmptyState icon={Info} title="暂无系统事件" description="系统自动化、账户状态与配置变更会记录在这里。" />}
        </>}
        {!loading && activeTotal > 0 && <div className="table-footer"><span>{activeTab === 'checkin' ? '签到执行结果与账户活动' : '工作空间自动化与系统事件'}</span><span>共 {activeTotal} 条记录</span></div>}
      </section>
      {!loading && activeTotal > 0 && <div className="mt-4 flex flex-wrap items-center justify-between gap-3 text-[11px] text-textSecondary">
        <span>第 <strong className="font-mono text-textPrimary">{activePage}</strong> / <strong className="font-mono text-textPrimary">{totalPages}</strong> 页，共 <strong className="font-mono text-textPrimary">{activeTotal}</strong> 条</span>
        <div className="flex items-center gap-2"><button type="button" className="btn btn-secondary btn-sm" disabled={activePage <= 1} onClick={() => setActivePage(activePage - 1)}><ChevronLeft size={13} />上一页</button><button type="button" className="btn btn-secondary btn-sm" disabled={activePage >= totalPages} onClick={() => setActivePage(activePage + 1)}>下一页<ChevronRight size={13} /></button></div>
      </div>}
    </div>
  );
}
