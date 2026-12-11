import type { LucideIcon } from 'lucide-react';
import { Search, X } from 'lucide-react';
import type { ReactNode } from 'react';

export function PageHeader({ title, description, actions }: {
  title: string;
  description?: string;
  actions?: ReactNode;
}) {
  return (
    <div className="page-heading">
      <div className="min-w-0">
        <h1 className="sr-only">{title}</h1>
        {description && <p className="m-0 truncate text-[11px] text-textSecondary">{description}</p>}
      </div>
      {actions && <div className="page-actions">{actions}</div>}
    </div>
  );
}

export function SearchInput({ value, onChange, placeholder, label = '搜索' }: {
  value: string;
  onChange: (value: string) => void;
  placeholder: string;
  label?: string;
}) {
  return (
    <div className="search-field">
      <Search size={13} aria-hidden="true" />
      <input aria-label={label} type="search" placeholder={placeholder} value={value} onChange={event => onChange(event.target.value)} />
      {value && <button type="button" aria-label="清空搜索" onClick={() => onChange('')}><X size={12} /></button>}
    </div>
  );
}

export function EmptyState({ icon: Icon, title, description, action }: {
  icon: LucideIcon;
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="empty-state">
      <div className="empty-icon"><Icon size={18} strokeWidth={1.5} /></div>
      <h3>{title}</h3>
      <p>{description}</p>
      {action && <div className="mt-3">{action}</div>}
    </div>
  );
}

export function StatusBadge({ children, tone = 'neutral', dot = true }: {
  children: ReactNode;
  tone?: 'success' | 'warning' | 'danger' | 'neutral' | 'primary';
  dot?: boolean;
}) {
  return <span className={`status-badge status-${tone}`}>{dot && <span className="status-dot" />}{children}</span>;
}

export function SummaryStrip({ items }: {
  items: { label: string; value: ReactNode; icon: LucideIcon; tone?: string }[];
}) {
  return (
    <div className="summary-strip">
      {items.map(({ label, value, icon: Icon, tone }) => (
        <div className="summary-item" key={label}>
          <div className={`summary-icon ${tone || ''}`}><Icon size={15} strokeWidth={1.7} /></div>
          <div><p>{label}</p><strong>{value}</strong></div>
        </div>
      ))}
    </div>
  );
}

export function TableSkeleton({ columns = 5 }: { columns?: number }) {
  return (
    <div className="table-skeleton" role="status" aria-label="正在加载数据">
      {Array.from({ length: 5 }, (_, row) => (
        <div key={row} style={{ gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` }}>
          {Array.from({ length: columns }, (_, column) => <span key={column} className="animate-pulse" />)}
        </div>
      ))}
    </div>
  );
}
