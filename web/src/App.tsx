import { useState, useEffect } from 'react';
import { Routes, Route, Navigate, useNavigate, NavLink, Outlet, useLocation } from 'react-router-dom';
import { getAuthToken } from './utils';
import {
  LayoutDashboard, Globe2, Users, History, Settings as SettingsIcon, LogOut,
  Moon, Sun, Layers3, Menu, X,
} from 'lucide-react';
import Login from './views/Login';
import Dashboard from './views/Dashboard';
import Sites from './views/Sites';
import Accounts from './views/Accounts';
import Logs from './views/Logs';
import Settings from './views/Settings';

function Brand() {
  return (
    <span className="brand">
      <span className="brand-mark"><Layers3 size={18} strokeWidth={1.8} /></span>
      <span className="brand-name">Aggr<span>Site</span></span>
    </span>
  );
}

const navItems = [
  { path: '/', label: '总览', icon: LayoutDashboard },
  { path: '/sites', label: '站点管理', icon: Globe2 },
  { path: '/accounts', label: '账户管理', icon: Users },
  { path: '/logs', label: '日志与事件', icon: History },
  { path: '/settings', label: '系统设置', icon: SettingsIcon },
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
        <button className="sidebar-close" aria-label="关闭导航" onClick={() => setMobileOpen(false)}><X size={18} /></button>
        <nav className="sidebar-nav">
          {navItems.map(({ path, label, icon: Icon }) => (
            <NavLink key={path} end={path === '/'} to={path} className={({ isActive }) => `sidebar-link ${isActive ? 'is-active' : ''}`}>
              <Icon size={16} strokeWidth={1.7} /><span>{label}</span>
            </NavLink>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="sidebar-profile">
            <span className="profile-avatar">A</span>
            <div><span>管理员</span><small>Administrator</small></div>
            <button onClick={handleLogout} title="退出登录" aria-label="退出登录"><LogOut size={15} /></button>
          </div>
        </div>
      </aside>
      <div className="app-body">
        <header className="app-topbar">
          <div className="topbar-left">
            <button className="mobile-menu icon-button" onClick={() => setMobileOpen(true)} aria-label="打开导航" aria-expanded={mobileOpen}><Menu size={18} /></button>
            <span className="topbar-title">{currentPage.label}</span>
          </div>
          <div className="topbar-right">
            <button className="icon-button" onClick={() => setThemeMode(previous => previous === 'light' ? 'dark' : 'light')} aria-label={themeMode === 'light' ? '切换深色模式' : '切换浅色模式'} title={themeMode === 'light' ? '切换深色模式' : '切换浅色模式'}>{themeMode === 'light' ? <Moon size={16} /> : <Sun size={16} />}</button>
          </div>
        </header>
        <main id="main-content" className="app-main"><Outlet /></main>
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
