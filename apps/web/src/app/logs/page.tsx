'use client';

import React, { useState, useEffect, useCallback } from 'react';
import {
  ScrollText,
  ShieldBan,
  Search,
  RefreshCw,
  Download,
  AlertTriangle,
  CheckCircle2,
  Unlock,
  Ban,
  FileText,
  X,
} from 'lucide-react';
import { DashboardShell } from '@/components/DashboardShell';
import { apiFetch } from '@/lib/api';

interface LogSource {
  id: string;
  name: string;
  category: string;
  path: string;
  available: boolean;
  size_bytes: number;
  size_human: string;
  updated_at?: string;
}

interface Fail2banJail {
  name: string;
  currently_failed: number;
  total_failed: number;
  currently_banned: number;
  total_banned: number;
  banned_ips: string[];
}

export default function LogsCenterPage() {
  const [activeTab, setActiveTab] = useState<'logs' | 'fail2ban'>('logs');
  const [sources, setSources] = useState<LogSource[]>([]);
  const [selectedSource, setSelectedSource] = useState('nginx-error');
  const [lineLimit, setLineLimit] = useState(200);
  const [searchQuery, setSearchQuery] = useState('');
  const [levelFilter, setLevelFilter] = useState<'' | 'error' | 'warn'>('');
  const [logLines, setLogLines] = useState<string[]>([]);
  const [logPath, setLogPath] = useState('');
  const [logNote, setLogNote] = useState<string | null>(null);
  const [autoRefresh, setAutoRefresh] = useState(false);
  const [loading, setLoading] = useState(true);

  // Fail2ban State
  const [f2bActive, setF2bActive] = useState(false);
  const [f2bInstalled, setF2bInstalled] = useState(false);
  const [f2bTotalBanned, setF2bTotalBanned] = useState(0);
  const [jails, setJails] = useState<Fail2banJail[]>([]);
  const [manualJail, setManualJail] = useState('sshd');
  const [manualIP, setManualIP] = useState('');
  const [actionBusy, setActionBusy] = useState(false);
  const [toast, setToast] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  const fetchSources = useCallback(async () => {
    try {
      const res = await apiFetch<{ sources: LogSource[] }>('/api/v1/logs/sources');
      if (res.success && res.data?.sources) {
        setSources(res.data.sources);
      }
    } catch {
      // ignore
    }
  }, []);

  const fetchTail = useCallback(async () => {
    setLoading(true);
    try {
      const params = new URLSearchParams({
        source: selectedSource,
        lines: String(lineLimit),
      });
      if (searchQuery.trim()) params.set('search', searchQuery.trim());
      if (levelFilter) params.set('level', levelFilter);

      const res = await apiFetch<{
        path: string;
        lines: string[];
        available: boolean;
        note?: string;
      }>(`/api/v1/logs/tail?${params.toString()}`);

      if (res.success && res.data) {
        setLogLines(res.data.lines || []);
        setLogPath(res.data.path || '');
        setLogNote(res.data.available ? null : res.data.note || 'Log file not available on this host');
      }
    } finally {
      setLoading(false);
    }
  }, [selectedSource, lineLimit, searchQuery, levelFilter]);

  const fetchFail2ban = useCallback(async () => {
    try {
      const res = await apiFetch<{
        installed: boolean;
        active: boolean;
        total_banned: number;
        jails: Fail2banJail[];
      }>('/api/v1/security/fail2ban/status');
      if (res.success && res.data) {
        setF2bInstalled(res.data.installed);
        setF2bActive(res.data.active);
        setF2bTotalBanned(res.data.total_banned || 0);
        setJails(res.data.jails || []);
        if (res.data.jails?.length && !res.data.jails.some((j) => j.name === manualJail)) {
          setManualJail(res.data.jails[0].name);
        }
      }
    } catch {
      // ignore
    }
  }, [manualJail]);

  useEffect(() => {
    fetchSources();
    fetchFail2ban();
  }, [fetchSources, fetchFail2ban]);

  useEffect(() => {
    fetchTail();
  }, [fetchTail]);

  useEffect(() => {
    if (!autoRefresh) return;
    const id = setInterval(() => {
      if (activeTab === 'logs') fetchTail();
      else fetchFail2ban();
    }, 5000);
    return () => clearInterval(id);
  }, [autoRefresh, activeTab, fetchTail, fetchFail2ban]);

  const handleDownloadLog = () => {
    const blob = new Blob([logLines.join('\n')], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${selectedSource}-${new Date().toISOString().slice(0, 10)}.log`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleFail2banAction = async (action: 'ban' | 'unban', jail: string, ip: string) => {
    if (!ip.trim()) return;
    setActionBusy(true);
    try {
      const res = await apiFetch<{ message?: string }>(`/api/v1/security/fail2ban/${action}`, {
        method: 'POST',
        body: JSON.stringify({ jail, ip: ip.trim() }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || `IP ${ip} updated in ${jail}` });
        if (action === 'ban') setManualIP('');
        fetchFail2ban();
      } else {
        setToast({ type: 'error', text: res.error?.message || `Failed to ${action} IP` });
      }
    } catch (err) {
      setToast({ type: 'error', text: err instanceof Error ? err.message : 'Request failed' });
    } finally {
      setActionBusy(false);
    }
  };

  const getLineClass = (line: string) => {
    const low = line.toLowerCase();
    if (low.includes('error') || low.includes('fatal') || low.includes('crit') || low.includes('421-') || low.includes('denied')) {
      return 'text-rose-400';
    }
    if (low.includes('warn') || low.includes('defer') || low.includes('ban ')) {
      return 'text-amber-300';
    }
    if (low.includes('status=sent') || low.includes('ok') || low.includes('pass')) {
      return 'text-emerald-400';
    }
    return 'text-slate-200';
  };

  return (
    <DashboardShell>
      <div className="space-y-4">
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-emerald-100 dark:bg-emerald-950/60 flex items-center justify-center text-emerald-600 dark:text-emerald-400">
              <ScrollText className="w-5 h-5" />
            </div>
            <div>
              <h1 className="text-base sm:text-lg font-extrabold text-slate-900 dark:text-white flex items-center gap-2">
                Centralized Log Center &amp; Fail2ban Manager
                <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-emerald-100 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800">
                  LIVE TAIL
                </span>
              </h1>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Inspect Nginx, PHP-FPM, MariaDB Slow Queries, Mail, Rspamd logs &amp; manage Fail2ban banned IPs in 1 click
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <button
              onClick={() => setAutoRefresh((v) => !v)}
              className={`px-3 py-1.5 rounded-lg text-xs font-semibold border transition cursor-pointer flex items-center gap-1.5 ${
                autoRefresh
                  ? 'bg-emerald-50 dark:bg-emerald-950/40 border-emerald-200 dark:border-emerald-800 text-emerald-700 dark:text-emerald-300'
                  : 'bg-slate-100 dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400'
              }`}
            >
              <span className={`w-2 h-2 rounded-full ${autoRefresh ? 'bg-emerald-500 animate-pulse' : 'bg-slate-400'}`} />
              Auto 5s
            </button>
            <button
              onClick={() => {
                fetchSources();
                if (activeTab === 'logs') fetchTail();
                else fetchFail2ban();
              }}
              className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700 flex items-center gap-1.5 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              Refresh
            </button>
          </div>
        </div>

        {toast && (
          <div
            className={`p-3 rounded-xl text-xs font-semibold flex items-center justify-between border ${
              toast.type === 'success'
                ? 'bg-emerald-50 dark:bg-emerald-950/40 border-emerald-200 dark:border-emerald-800 text-emerald-800 dark:text-emerald-200'
                : 'bg-rose-50 dark:bg-rose-950/40 border-rose-200 dark:border-rose-800 text-rose-800 dark:text-rose-200'
            }`}
          >
            <span>{toast.text}</span>
            <button onClick={() => setToast(null)} className="cursor-pointer">
              <X className="w-4 h-4" />
            </button>
          </div>
        )}

        {/* Tabs */}
        <div className="flex items-center gap-2 border-b border-slate-200 dark:border-slate-800 pb-2">
          <button
            onClick={() => setActiveTab('logs')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 transition cursor-pointer ${
              activeTab === 'logs'
                ? 'bg-[#16A34A] text-white shadow-xs'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <FileText className="w-3.5 h-3.5" />
            System &amp; Service Logs ({sources.length})
          </button>
          <button
            onClick={() => setActiveTab('fail2ban')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 transition cursor-pointer ${
              activeTab === 'fail2ban'
                ? 'bg-[#16A34A] text-white shadow-xs'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <ShieldBan className="w-3.5 h-3.5" />
            Fail2ban Banned IPs ({f2bTotalBanned})
          </button>
        </div>

        {/* TAB 1: Log Viewer */}
        {activeTab === 'logs' && (
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
            {/* Source List */}
            <div className="lg:col-span-3 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 p-3 space-y-1.5 h-fit">
              <div className="text-[11px] font-bold uppercase tracking-wider text-slate-500 px-2 pb-1">
                Log Sources
              </div>
              {sources.map((src) => (
                <button
                  key={src.id}
                  onClick={() => setSelectedSource(src.id)}
                  className={`w-full text-left px-3 py-2 rounded-lg text-xs transition cursor-pointer flex items-center justify-between gap-2 ${
                    selectedSource === src.id
                      ? 'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-800 dark:text-emerald-200 font-bold border border-emerald-200 dark:border-emerald-800'
                      : 'hover:bg-slate-50 dark:hover:bg-slate-800/60 text-slate-700 dark:text-slate-300'
                  }`}
                >
                  <div className="min-w-0">
                    <div className="truncate">{src.name}</div>
                    <div className="text-[10px] text-slate-400">{src.category}</div>
                  </div>
                  <span
                    className={`text-[10px] font-mono px-1.5 py-0.5 rounded shrink-0 ${
                      src.available
                        ? 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300'
                        : 'bg-slate-100 dark:bg-slate-900 text-slate-400'
                    }`}
                  >
                    {src.size_human}
                  </span>
                </button>
              ))}
            </div>

            {/* Log Terminal Viewer */}
            <div className="lg:col-span-9 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 overflow-hidden flex flex-col">
              <div className="p-3 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
                <div className="relative flex-1 min-w-[200px]">
                  <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
                  <input
                    type="text"
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="Filter log lines (IP, domain, 421, error, query)..."
                    className="w-full pl-8 pr-3 py-1.5 text-xs rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-emerald-500"
                  />
                </div>

                <div className="flex flex-wrap items-center gap-1.5 text-xs">
                  {(['', 'error', 'warn'] as const).map((lvl) => (
                    <button
                      key={lvl || 'all'}
                      onClick={() => setLevelFilter(lvl)}
                      className={`px-2.5 py-1 rounded-lg font-bold capitalize cursor-pointer ${
                        levelFilter === lvl
                          ? 'bg-[#16A34A] text-white'
                          : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300'
                      }`}
                    >
                      {lvl || 'All'}
                    </button>
                  ))}

                  <select
                    value={lineLimit}
                    onChange={(e) => setLineLimit(Number(e.target.value))}
                    className="px-2 py-1 rounded-lg bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-xs font-semibold text-slate-700 dark:text-slate-200"
                  >
                    <option value={100}>Last 100</option>
                    <option value={200}>Last 200</option>
                    <option value={500}>Last 500</option>
                    <option value={1000}>Last 1000</option>
                  </select>

                  <button
                    onClick={handleDownloadLog}
                    disabled={logLines.length === 0}
                    className="px-2.5 py-1 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 font-semibold flex items-center gap-1 cursor-pointer disabled:opacity-40"
                  >
                    <Download className="w-3.5 h-3.5" />
                    Export
                  </button>
                </div>
              </div>

              <div className="px-3 py-1.5 bg-slate-900 text-slate-400 text-[11px] font-mono flex items-center justify-between border-b border-slate-800">
                <span className="truncate">{logPath || selectedSource}</span>
                <span>{logLines.length} lines</span>
              </div>

              <div className="bg-[#0b101b] p-3.5 font-mono text-[11px] leading-relaxed overflow-auto max-h-[560px] space-y-0.5">
                {logNote ? (
                  <div className="text-amber-400 flex items-center gap-2 py-6 justify-center">
                    <AlertTriangle className="w-4 h-4" />
                    <span>{logNote}</span>
                  </div>
                ) : logLines.length === 0 ? (
                  <div className="text-slate-500 text-center py-8">No matching log entries found.</div>
                ) : (
                  logLines.map((line, idx) => (
                    <div key={idx} className={`whitespace-pre-wrap break-all ${getLineClass(line)}`}>
                      {line}
                    </div>
                  ))
                )}
              </div>
            </div>
          </div>
        )}

        {/* TAB 2: Fail2ban Manager */}
        {activeTab === 'fail2ban' && (
          <div className="space-y-4">
            {/* Status + Quick Manual Ban */}
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
              <div className="lg:col-span-5 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 flex items-center justify-between">
                <div>
                  <div className="text-xs font-semibold text-slate-500">Fail2ban Intrusion Prevention</div>
                  <div className="text-lg font-extrabold text-slate-900 dark:text-white mt-1 flex items-center gap-2">
                    {f2bActive ? (
                      <>
                        <CheckCircle2 className="w-5 h-5 text-emerald-500" />
                        Active ({jails.length} Jails)
                      </>
                    ) : (
                      <>
                        <AlertTriangle className="w-5 h-5 text-amber-500" />
                        {f2bInstalled ? 'Stopped' : 'Not Installed'}
                      </>
                    )}
                  </div>
                  <div className="text-xs text-slate-500 mt-0.5">
                    Currently banned IPs: <strong className="text-rose-600 dark:text-rose-400">{f2bTotalBanned}</strong>
                  </div>
                </div>
              </div>

              <div className="lg:col-span-7 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
                <div className="text-xs font-bold text-slate-800 dark:text-slate-100 mb-2">Manual IP Ban</div>
                <div className="flex flex-wrap items-center gap-2">
                  <select
                    value={manualJail}
                    onChange={(e) => setManualJail(e.target.value)}
                    className="px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-xs font-semibold text-slate-800 dark:text-slate-200"
                  >
                    {(jails.length ? jails.map((j) => j.name) : ['sshd', 'postfix-sasl', 'dovecot']).map((name) => (
                      <option key={name} value={name}>
                        {name}
                      </option>
                    ))}
                  </select>
                  <input
                    type="text"
                    value={manualIP}
                    onChange={(e) => setManualIP(e.target.value)}
                    placeholder="Enter IPv4 or IPv6 (e.g. 84.32.41.86)"
                    className="flex-1 min-w-[180px] px-3 py-2 text-xs font-mono rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-100"
                  />
                  <button
                    onClick={() => handleFail2banAction('ban', manualJail, manualIP)}
                    disabled={actionBusy || !manualIP.trim()}
                    className="px-4 py-2 rounded-lg bg-rose-600 hover:bg-rose-700 text-white text-xs font-bold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
                  >
                    <Ban className="w-3.5 h-3.5" />
                    Ban IP
                  </button>
                </div>
              </div>
            </div>

            {/* Jail Cards */}
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              {jails.map((jail) => (
                <div
                  key={jail.name}
                  className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 space-y-3"
                >
                  <div className="flex items-center justify-between border-b border-slate-100 dark:border-slate-800 pb-2">
                    <div className="font-bold text-sm text-slate-900 dark:text-white font-mono">{jail.name}</div>
                    <div className="flex items-center gap-2 text-[11px]">
                      <span className="px-2 py-0.5 rounded bg-amber-50 dark:bg-amber-950/50 text-amber-700 dark:text-amber-300 font-semibold">
                        Failed: {jail.currently_failed} ({jail.total_failed} total)
                      </span>
                      <span className="px-2 py-0.5 rounded bg-rose-50 dark:bg-rose-950/50 text-rose-700 dark:text-rose-300 font-bold">
                        Banned: {jail.currently_banned}
                      </span>
                    </div>
                  </div>

                  {jail.banned_ips.length === 0 ? (
                    <div className="text-xs text-slate-400 py-2">No currently banned IPs in this jail.</div>
                  ) : (
                    <div className="flex flex-wrap gap-2">
                      {jail.banned_ips.map((ip) => (
                        <div
                          key={ip}
                          className="inline-flex items-center gap-2 px-2.5 py-1 rounded-lg bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-xs font-mono text-rose-700 dark:text-rose-300"
                        >
                          <span>{ip}</span>
                          <button
                            onClick={() => handleFail2banAction('unban', jail.name, ip)}
                            disabled={actionBusy}
                            title="Unban IP"
                            className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-emerald-600 hover:bg-emerald-700 text-white text-[10px] font-sans font-bold cursor-pointer"
                          >
                            <Unlock className="w-2.5 h-2.5" />
                            Unban
                          </button>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </DashboardShell>
  );
}
