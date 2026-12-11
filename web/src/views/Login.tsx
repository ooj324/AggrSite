import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { ArrowRight, Eye, EyeOff } from 'lucide-react';
import { api } from '../api';
import { extractErrorMessage, setAuthToken } from '../utils';

export default function Login() {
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
      await api.post('/api/auth/check', { token: token.trim() });
      setAuthToken(token.trim());
      navigate('/', { replace: true });
    } catch (err) {
      const message = extractErrorMessage(err);
      setError(message === 'unauthorized' ? 'Token 无效，请重试。' : message);
      setAuthToken('');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="login-page">
      <div className="login-card animate-scale-in">
        <h1>登录</h1>
        <p className="login-description">输入管理员 Token 继续。</p>
        <form onSubmit={handleLogin}>
          <label htmlFor="admin-token-input">管理员 Token</label>
          <div className="login-token-field">
            <input
              id="admin-token-input"
              type={showToken ? 'text' : 'password'}
              placeholder="访问令牌"
              value={token}
              onChange={event => setToken(event.target.value)}
              autoFocus
              autoComplete="current-password"
              required
              aria-describedby={error ? 'login-error' : undefined}
              aria-invalid={!!error}
            />
            <button type="button" onClick={() => setShowToken(previous => !previous)} aria-label={showToken ? '隐藏 Token' : '显示 Token'}>
              {showToken ? <EyeOff size={14} /> : <Eye size={14} />}
            </button>
          </div>
          {error && <div id="login-error" role="alert" className="login-error">{error}</div>}
          <button type="submit" disabled={loading || !token.trim()} className="btn btn-primary login-submit">
            {loading ? <><span className="button-spinner" />验证中</> : <>登录<ArrowRight size={14} /></>}
          </button>
        </form>
      </div>
    </div>
  );
}
