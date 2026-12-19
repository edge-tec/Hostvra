'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { apiFetch } from '@/lib/api';

type Report = {
  checked_at: string;
  ssl?: { total: number; critical: number; expiring: number; unknown: number };
  backups?: { last_completed: string | null; failed: number; corrupt: number; verified: boolean };
  scan?: { status: string; infected?: number; completed?: string };
};

export default function OperationsSummary() {
  const [report, setReport] = useState<Report>();
  const [loading, setLoading] = useState(true);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let disposed = false;
    let pending = false;
    async function refresh() {
      if (pending || document.hidden) return;
      pending = true;
      setLoading(true);
      try {
        const result = await apiFetch<Report>('/api/v1/dashboard/operations');
        if (!disposed) setReport(result.data ?? undefined);
      } catch {
        if (!disposed) setReport(undefined);
      } finally {
        pending = false;
        if (!disposed) setLoading(false);
      }
    }
    refresh();
    const timer = setInterval(refresh, 60000);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      disposed = true;
      clearInterval(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [attempt]);

  const { ssl, backups, scan } = report ?? {};
  const last = backups?.last_completed;
  const stale = last && report && Date.parse(report.checked_at) - Date.parse(last) > 86400000;
  const cards = [
    {
      href: '/ssl', title: 'Website certificates',
      attention: !ssl || !ssl.total || ssl.critical || ssl.expiring || ssl.unknown,
      text: ssl && (ssl.total ? `${ssl.critical} expired or failed · ${ssl.expiring} due within 30 days · ${ssl.unknown} undated` : 'No certificates recorded'),
    },
    {
      href: '/backups', title: 'Backup snapshots',
      attention: !last || stale || !backups?.verified || backups.failed || backups.corrupt,
      text: backups && (last ? `${new Date(last).toLocaleString()} · ${backups.verified ? 'Verified' : 'Unverified'}${stale ? ' · Over 24h old' : ''}` : 'No usable snapshot recorded') +
        ` · ${backups.failed} failed · ${backups.corrupt} corrupt`,
    },
    {
      href: '/security', title: 'Latest security scan',
      attention: scan?.status !== 'completed' || scan.infected,
      text: scan && (scan.status === 'none' ? 'No scans recorded' : scan.status === 'completed'
        ? `${scan.infected} infected files · ${scan.completed ? new Date(scan.completed).toLocaleString() : 'Time unavailable'}`
        : `Scan status · ${scan.status}`),
    },
  ];
  return (
    <section aria-label="Hosting checks" className="space-y-2">
      <div className="flex flex-wrap items-center gap-3 text-xs text-slate-500 dark:text-slate-400">
        <h2 className="font-bold text-slate-900 dark:text-white">Hosting checks</h2>
        <span role="status">{loading ? 'Checking…' : report ? 'Checked ' + new Date(report.checked_at).toLocaleTimeString() : 'Unable to load checks'}</span>
        <button disabled={loading} onClick={() => setAttempt(n => n + 1)} className="ml-auto font-semibold underline disabled:opacity-50">Refresh checks</button>
      </div>
      <div className="grid gap-3 md:grid-cols-3">
        {cards.map(card => (
          <Link key={card.href} href={card.href} className="rounded-xl border border-slate-200 bg-white p-4 hover:border-emerald-500 dark:bg-surface-900 dark:border-surface-700">
            <h3 className="text-sm font-bold text-slate-900 dark:text-white">{card.title} →</h3>
            <p className={`mt-1 text-xs leading-5 ${card.attention ? 'text-amber-800 dark:text-amber-300' : 'text-emerald-700 dark:text-emerald-400'}`}>
              {card.text || (loading ? 'Checking…' : 'Data unavailable')}
            </p>
          </Link>
        ))}
      </div>
    </section>
  );
}
