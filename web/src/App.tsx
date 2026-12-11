import { useState, useEffect } from 'react';
import { Routes, Route, Navigate, useNavigate, NavLink, Outlet, useLocation } from 'react-router-dom';
import { extractErrorMessage, getAuthToken, setAuthToken } from './utils';
import { api } from './api';
import {
  LayoutDashboard, Globe2, Users, History, Settings as SettingsIcon, LogOut,
  Moon, Sun, ArrowUpRight, ArrowRight, ShieldCheck, Layers3, Menu, X, ChevronRight,
  Eye, EyeOff, Wallet, CalendarCheck, Command,
} from 'lucide-react';
import Dashboard from './views/Dashboard';
import Sites from './views/Sites';
import Accounts from './views/Accounts';
import Logs from './views/Logs';
import Settings from './views/Settings';

function Brand({ compact = false }: { compact?: boolean }) {
  return (
    <span className="brand">
      <span className="brand-mark"><Layers3 size={23} strokeWidth={1.8} /></span>
      {!compact && <span className="brand-name">Aggr<span>Site</span><small>API WORKSPACE</small></span>}
    </span>
  );
}

function Login() {
  const [token, setToken] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [showToken, setShowToken] = useState(false);
  const navigate = useNavigate();

  const handleLogin = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!token.trim() || loading) return;
    setError('');
    setLoading(true);
    try {
      setAuthToken(token.trim());
      await api.get('/api/platforms');
      navigate('/', { replace: true });
    } catch (err) {
      setError(`登录失败：${extractErrorMessage(err)}`);
      setAuthToken('');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="login-page">
      <section className="login-story">
        <Brand />
        <div className="login-story-content">
          <span className="login-kicker"><span /> 为每一个 API 连接，井然有序。</span>
          <h1>多平台。<br />一个<span>工作空间。</span></h1>
          <p>让分散的账户回到一处。<br />从余额管理到自动签到，一览全局，轻松掌控。</p>
          <div className="login-orbit" aria-hidden="true">
            <div className="orbit-ring orbit-ring-outer" />
            <div className="orbit-ring orbit-ring-inner" />
            <div className="orbit-center"><Layers3 size={36} strokeWidth={1.3} /></div>
            <div className="orbit-node orbit-node-one"><Globe2 size={22} /><span>站点连接</span></div>
            <div className="orbit-node orbit-node-two"><Wallet size={22} /><span>资产总览</span></div>
            <div className="orbit-node orbit-node-three"><CalendarCheck size={22} /><span>自动签到</span></div>
          </div>
        </div>
        <div className="login-story-footer"><span>为高效管理而生</span><span>AggrSite © {new Date().getFullYear()}</span></div>
      </section>
      <section className="login-form-panel">
        <div className="login-mobile-brand"><Brand /></div>
        <div className="login-form-content animate-fade-in">
          <span className="login-form-icon"><Command size={24} strokeWidth={1.6} /></span>
          <p className="eyebrow">YOUR WORKSPACE, CONNECTED</p>
          <h2>欢迎回来</h2>
          <p className="login-description">登录控制台，掌握所有平台的最新状态。</p>
          <form onSubmit={handleLogin}>
            <label htmlFor="admin-token-input">管理员 Token</label>
            <div className="login-token-field">
              <ShieldCheck size={18} />
              <input id="admin-token-input" type={showToken ? 'text' : 'password'} placeholder="输入您的管理员访问令牌" value={token} onChange={event => setToken(event.target.value)} autoFocus autoComplete="current-password" required aria-describedby={error ? 'login-error' : 'token-help'} aria-invalid={!!error} />
              <button type="button" onClick={() => setShowToken(previous => !previous)} aria-label={showToken ? '隐藏 Token' : '显示 Token'}>{showToken ? <EyeOff size={17} /> : <Eye size={17} />}</button>
            </div>
            <p id="token-help" className="login-help">使用部署时配置的管理员 Token 访问工作空间。</p>
            {error && <div id="login-error" role="alert" className="login-error">{error}</div>}
            <button type="submit" disabled={loading || !token.trim()} className="btn btn-primary login-submit">
              {loading ? <><span className="button-spinner" />正在验证</> : <>进入工作空间<ArrowRight size={18} /></>}
            </button>
          </form>
          <div className="login-security"><ShieldCheck size={15} /><span>专属管理入口 · Token 身份验证</span></div>
        </div>
        <p className="login-bottom-note">连接更简单，管理更从容。</p>
      </section>
    </div>
  );
}

const navItems = [
  { path: '/', label: '总览', english: 'Overview', icon: LayoutDashboard },
  { path: '/sites', label: '站点管理', english: 'Sites', icon: Globe2 },
  { path: '/accounts', label: '账户管理', english: 'Accounts', icon: Users },
  { path: '/logs', label: '日志与事件', english: 'Activity', icon: History },
  { path: '/settings', label: '系统设置', english: 'Settings', icon: SettingsIcon },
];

function Layout() {
  const navigate = useNavigate();
  const location = useLocation();
  const [mobileOpen, setMobileOpen] = useState(false);
  const [themeMode, setThemeMode] = useState<'light' | 'dark'>(() => localStorage.getItem('theme') === 'dark' ? 'dark' : 'light');
  const currentPage = navItems.find(item => item.path === location.pathname) || navItems[0];

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', themeMode);
    localStorage.setItem('theme', themeMode);
  }, [themeMode]);

  useEffect(() => {
    document.title = `${currentPage.label} · AggrSite`;
    setMobileOpen(false);
  }, [location.pathname, currentPage.label]);

  useEffect(() => {
    if (!mobileOpen) return;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const onKeyDown = (event: KeyboardEvent) => { if (event.key === 'Escape') setMobileOpen(false); };
    document.addEventListener('keydown', onKeyDown);
    return () => { document.body.style.overflow = previousOverflow; document.removeEventListener('keydown', onKeyDown); };
  }, [mobileOpen]);

  const handleLogout = () => {
    localStorage.removeItem('aggrsite_token');
    navigate('/login', { replace: true });
  };

  return (
    <div className="app-shell">
      <a href="#main-content" className="skip-link">跳转到主要内容</a>
      {mobileOpen && <button className="sidebar-backdrop" aria-label="关闭导航" onClick={() => setMobileOpen(false)} />}
      <aside className={`app-sidebar ${mobileOpen ? 'is-open' : ''}`} aria-label="主导航">
        <NavLink to="/" className="sidebar-brand" aria-label="AggrSite 总览"><Brand /></NavLink>
        <button className="sidebar-close" aria-label="关闭导航" onClick={() => setMobileOpen(false)}><X size={20} /></button>
        <div className="workspace-switch"><span className="workspace-avatar">A</span><div><strong>我的工作空间</strong><span>个人 API 管理中心</span></div><span className="workspace-indicator" /></div>
        <div className="nav-section-label">工作空间 <span>WORKSPACE</span></div>
        <nav>
          {navItems.slice(0, 4).map(({ path, label, icon: Icon }) => <NavLink key={path} end={path === '/'} to={path} className={({ isActive }) => `sidebar-link ${isActive ? 'is-active' : ''}`}><Icon size={19} strokeWidth={1.7} /><span>{label}</span><ChevronRight size={14} className="nav-arrow" /></NavLink>)}
        </nav>
        <div className="nav-section-label nav-section-system">偏好设置 <span>PREFERENCES</span></div>
        <NavLink to="/settings" className={({ isActive }) => `sidebar-link ${isActive ? 'is-active' : ''}`}><SettingsIcon size={19} strokeWidth={1.7} /><span>系统设置</span><ChevronRight size={14} className="nav-arrow" /></NavLink>
        <div className="sidebar-bottom">
          <div className="sidebar-tip"><span className="tip-icon"><Layers3 size={20} strokeWidth={1.5} /></span><strong>让管理自动发生</strong><p>设置定时任务，让签到和余额同步自动完成。</p><NavLink to="/settings">配置自动化 <ArrowUpRight size={14} /></NavLink></div>
          <div className="sidebar-profile"><span className="profile-avatar">AD</span><div><strong>管理员</strong><span>Administrator</span></div><button onClick={handleLogout} title="退出登录" aria-label="退出登录"><LogOut size={17} /></button></div>
        </div>
      </aside>
      <div className="app-body">
        <header className="app-topbar">
          <div className="topbar-left"><button className="mobile-menu icon-button" onClick={() => setMobileOpen(true)} aria-label="打开导航" aria-expanded={mobileOpen}><Menu size={21} /></button><span className="breadcrumb-root">工作空间</span><ChevronRight size={13} /><span className="breadcrumb-current">{currentPage.label}</span></div>
          <div className="topbar-right"><span className="topbar-date">{new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric', weekday: 'long' }).format(new Date())}</span><span className="topbar-divider" /><button className="icon-button" onClick={() => setThemeMode(previous => previous === 'light' ? 'dark' : 'light')} aria-label={themeMode === 'light' ? '切换深色模式' : '切换浅色模式'} title={themeMode === 'light' ? '切换深色模式' : '切换浅色模式'}>{themeMode === 'light' ? <Moon size={18} /> : <Sun size={18} />}</button><span className="topbar-avatar" title="管理员">A</span></div>
        </header>
        <main id="main-content" className="app-main"><Outlet /></main>
        <footer className="app-footer"><span>AggrSite <span className="footer-dot">·</span> 连接有序，管理自如。</span><span>YOUR APIS. ONE PLACE.</span></footer>
      </div>
    </div>
  );
}

function ProtectedLayout() {
  return getAuthToken() ? <Layout /> : <Navigate to="/login" replace />;
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route element={<ProtectedLayout />}>
        <Route index element={<Dashboard />} />
        <Route path="sites" element={<Sites />} />
        <Route path="accounts" element={<Accounts />} />
        <Route path="logs" element={<Logs />} />
        <Route path="settings" element={<Settings />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
