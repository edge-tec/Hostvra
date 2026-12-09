'use client';

import React, { useState, useEffect, useCallback, useMemo } from 'react';
import {
  Activity,
  Cpu,
  HardDrive,
  Network,
  RefreshCw,
  Search,
  Skull,
  ShieldCheck,
  AlertTriangle,
  Gauge,
  MemoryStick,
  Radio,
  X,
} from 'lucide-react';
import { DashboardShell } from '@/components/DashboardShell';
import { apiFetch } from '@/lib/api';

interface MonitorSample {
  ts: number;
  time: string;
  cpu_percent: number;
  load_1m: number;
  load_5m: number;
  load_15m: number;
  ram_percent: number;
  ram_used_mb: number;
  ram_total_mb: number;
  swap_percent: number;
  swap_used_mb: number;
  swap_total_mb: number;
  disk_percent: number;
  net_up_kbps: number;
  net_down_kbps: number;
  disk_read_kbps: number;
  disk_write_kbps: number;
}

interface MonitorSummary {
  avg_cpu: number;
  peak_cpu: number;
  current_cpu: number;
  peak_load_1m: number;
  current_load_1m: number;
  avg_ram: number;
  peak_ram: number;
  current_ram: number;
  current_swap: number;
  current_disk: number;
  peak_net_up_kbps: number;
  peak_net_down_kbps: number;
  peak_disk_read_kbps: number;
  peak_disk_write_kbps: number;
  cores: number;
}

interface ProcessInfo {
  pid: number;
  user: string;
  cpu_percent: number;
  mem_percent: number;
  rss_mb: number;
  state: string;
  elapsed: string;
  name: string;
  command: string;
  protected: boolean;
}

interface ListeningSocket {
  proto: string;
  local_addr: string;
  port: string;
  state: string;
  process: string;
}

function formatKbps(kbps: number): string {
  if (kbps >= 1024 * 1024) return `${(kbps / (1024 * 1024)).toFixed(1)} GB/s`;
  if (kbps >= 1024) return `${(kbps / 1024).toFixed(1)} MB/s`;
  return `${Math.round(kbps)} KB/s`;
}

function MiniAreaChart({
  title,
  subtitle,
  samples,
  series1,
  series2,
  unit = '%',
  fixedMax,
}: {
  title: string;
  subtitle: string;
  samples: MonitorSample[];
  series1: { label: string; color: string; get: (s: MonitorSample) => number };
  series2?: { label: string; color: string; get: (s: MonitorSample) => number };
  unit?: string;
  fixedMax?: number;
}) {
  const { path1, area1, path2, maxVal, last1, last2 } = useMemo(() => {
    const w = 520;
    const h = 150;
    const padY = 12;
    const usableH = h - padY * 2;
    if (!samples.length) {
      return { path1: '', area1: '', path2: '', maxVal: fixedMax || 100, last1: 0, last2: 0 };
    }
    const vals1 = samples.map(series1.get);
    const vals2 = series2 ? samples.map(series2.get) : [];
    const peak = Math.max(1, ...vals1, ...vals2);
    const maxY = fixedMax ? Math.max(fixedMax, peak) : Math.ceil(peak * 1.2);
    const stepX = samples.length > 1 ? w / (samples.length - 1) : w;

    const toPath = (vals: number[]) =>
      vals
        .map((v, i) => {
          const x = samples.length > 1 ? i * stepX : w / 2;
          const y = h - padY - (Math.max(0, v) / maxY) * usableH;
          return `${i === 0 ? 'M' : 'L'} ${x.toFixed(1)} ${y.toFixed(1)}`;
        })
        .join(' ');

    const p1 = toPath(vals1);
    const a1 = samples.length > 1 ? `${p1} L ${w} ${h - padY} L 0 ${h - padY} Z` : '';
    const p2 = series2 ? toPath(vals2) : '';

    return {
      path1: p1,
      area1: a1,
      path2: p2,
      maxVal: maxY,
      last1: vals1[vals1.length - 1] ?? 0,
      last2: vals2.length ? vals2[vals2.length - 1] : 0,
    };
  }, [samples, series1, series2, fixedMax]);

  const fmtVal = (v: number) => (unit === 'kbps' ? formatKbps(v) : `${v.toFixed(1)}${unit}`);

  return (
    <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
      <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
        <div>
          <h3 className="text-sm font-bold text-slate-900 dark:text-white">{title}</h3>
          <p className="text-[11px] text-slate-500 dark:text-slate-400">{subtitle}</p>
        </div>
        <div className="flex items-center gap-3 text-xs font-semibold">
          <span className="flex items-center gap-1.5 text-slate-700 dark:text-slate-200">
            <span className="w-2.5 h-2.5 rounded-full" style={{ backgroundColor: series1.color }} />
            {series1.label}: <span className="font-mono">{fmtVal(last1)}</span>
          </span>
          {series2 && (
            <span className="flex items-center gap-1.5 text-slate-700 dark:text-slate-200">
              <span className="w-2.5 h-2.5 rounded-full" style={{ backgroundColor: series2.color }} />
              {series2.label}: <span className="font-mono">{fmtVal(last2)}</span>
            </span>
          )}
        </div>
      </div>

      <div className="relative w-full h-40">
        <svg viewBox="0 0 520 150" className="w-full h-full overflow-visible" preserveAspectRatio="none">
          {[0.25, 0.5, 0.75, 1].map((frac) => {
            const y = 12 + (1 - frac) * 126;
            return (
              <line
                key={frac}
                x1="0"
                y1={y}
                x2="520"
                y2={y}
                stroke="currentColor"
                className="text-slate-200 dark:text-slate-800"
                strokeDasharray="3 3"
                strokeWidth="1"
              />
            );
          })}
          {area1 && <path d={area1} fill={series1.color} fillOpacity="0.12" />}
          {path1 && <path d={path1} fill="none" stroke={series1.color} strokeWidth="2.2" strokeLinecap="round" />}
          {path2 && series2 && (
            <path d={path2} fill="none" stroke={series2.color} strokeWidth="2" strokeDasharray="4 2" strokeLinecap="round" />
          )}
        </svg>
        <div className="flex justify-between text-[10px] font-mono text-slate-400 mt-1">
          <span>{samples[0]?.time || '--:--'}</span>
          <span>Max: {fmtVal(maxVal)}</span>
          <span>{samples[samples.length - 1]?.time || '--:--'}</span>
        </div>
      </div>
    </div>
  );
}

export default function MonitorPage() {
  const [activeTab, setActiveTab] = useState<'history' | 'processes' | 'ports'>('history');
  const [range, setRange] = useState<'1h' | '6h' | '24h' | '7d'>('1h');
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [toast, setToast] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  const [samples, setSamples] = useState<MonitorSample[]>([]);
  const [summary, setSummary] = useState<MonitorSummary | null>(null);
  const [processes, setProcesses] = useState<ProcessInfo[]>([]);
  const [totalProcesses, setTotalProcesses] = useState(0);
  const [procSort, setProcSort] = useState<'cpu' | 'mem'>('cpu');
  const [procSearch, setProcSearch] = useState('');
  const [sockets, setSockets] = useState<ListeningSocket[]>([]);

  const [killTarget, setKillTarget] = useState<ProcessInfo | null>(null);
  const [killing, setKilling] = useState(false);

  const fetchAll = useCallback(async () => {
    try {
      const [histRes, procRes, portRes] = await Promise.all([
        apiFetch<{ samples: MonitorSample[]; summary: MonitorSummary }>(`/api/v1/monitor/history?range=${range}`),
        apiFetch<{ processes: ProcessInfo[]; total: number }>(
          `/api/v1/monitor/processes?sort=${procSort}&limit=60&search=${encodeURIComponent(procSearch)}`
        ),
        apiFetch<{ sockets: ListeningSocket[] }>('/api/v1/monitor/connections'),
      ]);

      if (histRes.success && histRes.data) {
        setSamples(histRes.data.samples || []);
        setSummary(histRes.data.summary || null);
        setError(null);
      } else if (histRes.error) {
        setError(histRes.error.message);
      }

      if (procRes.success && procRes.data) {
        setProcesses(procRes.data.processes || []);
        setTotalProcesses(procRes.data.total || 0);
      }

      if (portRes.success && portRes.data) {
        setSockets(portRes.data.sockets || []);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load monitor telemetry');
    } finally {
      setLoading(false);
    }
  }, [range, procSort, procSearch]);

  useEffect(() => {
    fetchAll();
  }, [fetchAll]);

  useEffect(() => {
    if (!autoRefresh) return;
    const id = setInterval(fetchAll, 5000);
    return () => clearInterval(id);
  }, [autoRefresh, fetchAll]);

  const handleKillProcess = async (signal: 'TERM' | 'KILL') => {
    if (!killTarget) return;
    setKilling(true);
    try {
      const res = await apiFetch<{ message?: string }>(`/api/v1/monitor/processes/${killTarget.pid}/kill`, {
        method: 'POST',
        body: JSON.stringify({ signal }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || `Sent SIG${signal} to PID ${killTarget.pid}` });
        setKillTarget(null);
        setTimeout(fetchAll, 600);
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to kill process' });
      }
    } catch (err) {
      setToast({ type: 'error', text: err instanceof Error ? err.message : 'Failed to kill process' });
    } finally {
      setKilling(false);
    }
  };

  return (
    <DashboardShell>
      <div className="space-y-4">
        {/* Header Bar */}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-emerald-100 dark:bg-emerald-950/60 flex items-center justify-center text-emerald-600 dark:text-emerald-400">
              <Activity className="w-5 h-5" />
            </div>
            <div>
              <h1 className="text-base sm:text-lg font-extrabold text-slate-900 dark:text-white flex items-center gap-2">
                System Monitor &amp; Process Manager
                <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-emerald-100 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800">
                  LIVE 7D HISTORY
                </span>
              </h1>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Historical CPU, Load, RAM, Swap, Disk I/O, Network metrics &amp; 1-click live process control
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {/* Range Selector */}
            <div className="flex items-center rounded-lg bg-slate-100 dark:bg-slate-800 p-0.5 border border-slate-200 dark:border-slate-700">
              {(['1h', '6h', '24h', '7d'] as const).map((r) => (
                <button
                  key={r}
                  onClick={() => setRange(r)}
                  className={`px-2.5 py-1 rounded-md text-xs font-bold uppercase transition cursor-pointer ${
                    range === r
                      ? 'bg-[#16A34A] text-white shadow-xs'
                      : 'text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white'
                  }`}
                >
                  {r}
                </button>
              ))}
            </div>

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
              onClick={fetchAll}
              className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700 flex items-center gap-1.5 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              Refresh
            </button>
          </div>
        </div>

        {/* Toast / Error */}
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
        {error && (
          <div className="p-3 rounded-xl bg-amber-50 dark:bg-amber-950/30 border border-amber-200 dark:border-amber-800 text-amber-800 dark:text-amber-300 text-xs flex items-center gap-2">
            <AlertTriangle className="w-4 h-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        {/* 4 Summary KPI Cards */}
        <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-3">
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
            <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400 font-semibold">
              <span>CPU Compute ({summary?.cores || 1} Cores)</span>
              <Cpu className="w-4 h-4 text-emerald-600" />
            </div>
            <div className="text-2xl font-extrabold text-slate-900 dark:text-white mt-1.5 font-mono">
              {summary ? `${summary.current_cpu.toFixed(1)}%` : '--'}
            </div>
            <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-1">
              Avg: <strong>{summary?.avg_cpu.toFixed(1) ?? 0}%</strong> · Peak:{' '}
              <strong className="text-rose-600 dark:text-rose-400">{summary?.peak_cpu.toFixed(1) ?? 0}%</strong>
            </div>
          </div>

          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
            <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400 font-semibold">
              <span>System Load (1m)</span>
              <Gauge className="w-4 h-4 text-amber-500" />
            </div>
            <div className="text-2xl font-extrabold text-slate-900 dark:text-white mt-1.5 font-mono">
              {summary ? summary.current_load_1m.toFixed(2) : '--'}
            </div>
            <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-1">
              Window Peak: <strong>{summary?.peak_load_1m.toFixed(2) ?? '0.00'}</strong> · Processes:{' '}
              <strong>{totalProcesses}</strong>
            </div>
          </div>

          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
            <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400 font-semibold">
              <span>RAM &amp; Swap</span>
              <MemoryStick className="w-4 h-4 text-sky-500" />
            </div>
            <div className="text-2xl font-extrabold text-slate-900 dark:text-white mt-1.5 font-mono">
              {summary ? `${summary.current_ram.toFixed(1)}%` : '--'}
            </div>
            <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-1">
              Peak RAM: <strong>{summary?.peak_ram.toFixed(1) ?? 0}%</strong> · Swap:{' '}
              <strong>{summary?.current_swap.toFixed(1) ?? 0}%</strong>
            </div>
          </div>

          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
            <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400 font-semibold">
              <span>Disk &amp; Network Peak</span>
              <HardDrive className="w-4 h-4 text-purple-500" />
            </div>
            <div className="text-2xl font-extrabold text-slate-900 dark:text-white mt-1.5 font-mono">
              {summary ? `${summary.current_disk.toFixed(1)}%` : '--'}
            </div>
            <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-1 truncate">
              Net ↓ {formatKbps(summary?.peak_net_down_kbps || 0)} · Disk W {formatKbps(summary?.peak_disk_write_kbps || 0)}
            </div>
          </div>
        </div>

        {/* Navigation Tabs */}
        <div className="flex items-center gap-2 border-b border-slate-200 dark:border-slate-800 pb-2">
          <button
            onClick={() => setActiveTab('history')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 transition cursor-pointer ${
              activeTab === 'history'
                ? 'bg-[#16A34A] text-white shadow-xs'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <Activity className="w-3.5 h-3.5" />
            Resource History ({samples.length} pts)
          </button>
          <button
            onClick={() => setActiveTab('processes')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 transition cursor-pointer ${
              activeTab === 'processes'
                ? 'bg-[#16A34A] text-white shadow-xs'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <Cpu className="w-3.5 h-3.5" />
            Live Process Manager ({totalProcesses})
          </button>
          <button
            onClick={() => setActiveTab('ports')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 transition cursor-pointer ${
              activeTab === 'ports'
                ? 'bg-[#16A34A] text-white shadow-xs'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <Radio className="w-3.5 h-3.5" />
            Listening Ports ({sockets.length})
          </button>
        </div>

        {/* TAB 1: Historical Charts */}
        {activeTab === 'history' && (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <MiniAreaChart
              title="CPU Utilization (%)"
              subtitle={`Window: ${range.toUpperCase()} · Collected every 60s`}
              samples={samples}
              series1={{ label: 'CPU', color: '#16a34a', get: (s) => s.cpu_percent }}
              fixedMax={100}
            />
            <MiniAreaChart
              title="System Load Average"
              subtitle="1-minute & 5-minute load distribution"
              samples={samples}
              series1={{ label: '1m Load', color: '#ef4444', get: (s) => s.load_1m }}
              series2={{ label: '5m Load', color: '#f59e0b', get: (s) => s.load_5m }}
              unit=""
            />
            <MiniAreaChart
              title="Physical RAM & Swap (%)"
              subtitle="Memory allocation and swap pressure"
              samples={samples}
              series1={{ label: 'RAM', color: '#0284c7', get: (s) => s.ram_percent }}
              series2={{ label: 'Swap', color: '#9333ea', get: (s) => s.swap_percent }}
              fixedMax={100}
            />
            <MiniAreaChart
              title="Network & Disk Throughput"
              subtitle="Upstream / Downstream bandwidth (KB/s)"
              samples={samples}
              series1={{ label: 'Net Down', color: '#10b981', get: (s) => s.net_down_kbps }}
              series2={{ label: 'Net Up', color: '#f59e0b', get: (s) => s.net_up_kbps }}
              unit="kbps"
            />
          </div>
        )}

        {/* TAB 2: Live Process Manager */}
        {activeTab === 'processes' && (
          <div className="rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm overflow-hidden">
            <div className="p-3.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-3">
              <div className="relative flex-1 min-w-[220px] max-w-md">
                <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
                <input
                  type="text"
                  value={procSearch}
                  onChange={(e) => setProcSearch(e.target.value)}
                  placeholder="Filter by PID, user, or command (e.g. mariadb, php, postfix)..."
                  className="w-full pl-9 pr-3 py-1.5 text-xs rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-emerald-500"
                />
              </div>
              <div className="flex items-center gap-2 text-xs">
                <span className="text-slate-500 dark:text-slate-400 font-semibold">Sort by:</span>
                <button
                  onClick={() => setProcSort('cpu')}
                  className={`px-3 py-1 rounded-lg font-bold cursor-pointer ${
                    procSort === 'cpu'
                      ? 'bg-[#16A34A] text-white'
                      : 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300'
                  }`}
                >
                  CPU %
                </button>
                <button
                  onClick={() => setProcSort('mem')}
                  className={`px-3 py-1 rounded-lg font-bold cursor-pointer ${
                    procSort === 'mem'
                      ? 'bg-[#16A34A] text-white'
                      : 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300'
                  }`}
                >
                  Memory %
                </button>
              </div>
            </div>

            <div className="overflow-x-auto">
              <table className="w-full text-xs text-left">
                <thead className="bg-slate-50 dark:bg-slate-900/70 text-slate-600 dark:text-slate-400 border-b border-slate-200 dark:border-slate-800">
                  <tr>
                    <th className="px-3.5 py-2.5 font-bold">PID</th>
                    <th className="px-3.5 py-2.5 font-bold">User</th>
                    <th className="px-3.5 py-2.5 font-bold">CPU %</th>
                    <th className="px-3.5 py-2.5 font-bold">RAM</th>
                    <th className="px-3.5 py-2.5 font-bold">State</th>
                    <th className="px-3.5 py-2.5 font-bold">Uptime</th>
                    <th className="px-3.5 py-2.5 font-bold">Command</th>
                    <th className="px-3.5 py-2.5 font-bold text-right">Action</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                  {processes.map((p) => (
                    <tr key={p.pid} className="hover:bg-slate-50/80 dark:hover:bg-slate-800/40">
                      <td className="px-3.5 py-2 font-mono font-bold text-slate-800 dark:text-slate-200">{p.pid}</td>
                      <td className="px-3.5 py-2 text-slate-600 dark:text-slate-300">{p.user}</td>
                      <td className="px-3.5 py-2 font-mono">
                        <span
                          className={`px-1.5 py-0.5 rounded font-bold ${
                            p.cpu_percent >= 80
                              ? 'bg-rose-100 dark:bg-rose-950/60 text-rose-700 dark:text-rose-300'
                              : p.cpu_percent >= 30
                                ? 'bg-amber-100 dark:bg-amber-950/60 text-amber-700 dark:text-amber-300'
                                : 'text-slate-700 dark:text-slate-300'
                          }`}
                        >
                          {p.cpu_percent.toFixed(1)}%
                        </span>
                      </td>
                      <td className="px-3.5 py-2 font-mono text-slate-700 dark:text-slate-300 whitespace-nowrap">
                        {p.mem_percent.toFixed(1)}% ({p.rss_mb.toFixed(0)} MB)
                      </td>
                      <td className="px-3.5 py-2 font-mono text-slate-500">{p.state}</td>
                      <td className="px-3.5 py-2 font-mono text-slate-500 whitespace-nowrap">{p.elapsed}</td>
                      <td className="px-3.5 py-2 font-mono text-[11px] text-slate-700 dark:text-slate-300 max-w-md truncate" title={p.command}>
                        {p.command}
                      </td>
                      <td className="px-3.5 py-2 text-right">
                        {p.protected ? (
                          <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400 text-[10px] font-semibold">
                            <ShieldCheck className="w-3 h-3" />
                            Protected
                          </span>
                        ) : (
                          <button
                            onClick={() => setKillTarget(p)}
                            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-rose-50 dark:bg-rose-950/40 hover:bg-rose-600 text-rose-600 dark:text-rose-400 hover:text-white border border-rose-200 dark:border-rose-800 text-[11px] font-bold transition cursor-pointer"
                          >
                            <Skull className="w-3 h-3" />
                            Kill
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                  {processes.length === 0 && (
                    <tr>
                      <td colSpan={8} className="px-4 py-8 text-center text-slate-400">
                        No matching processes found.
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>
        )}

        {/* TAB 3: Listening Ports */}
        {activeTab === 'ports' && (
          <div className="rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm overflow-hidden">
            <div className="p-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
              <div className="flex items-center gap-2 text-xs font-bold text-slate-800 dark:text-slate-100">
                <Network className="w-4 h-4 text-emerald-600" />
                Active Listening Network Sockets
              </div>
              <span className="text-[11px] text-slate-500">{sockets.length} listeners</span>
            </div>
            <div className="overflow-x-auto">
              <table className="w-full text-xs text-left">
                <thead className="bg-slate-50 dark:bg-slate-900/70 text-slate-600 dark:text-slate-400 border-b border-slate-200 dark:border-slate-800">
                  <tr>
                    <th className="px-4 py-2.5 font-bold">Protocol</th>
                    <th className="px-4 py-2.5 font-bold">Port</th>
                    <th className="px-4 py-2.5 font-bold">Bind Address</th>
                    <th className="px-4 py-2.5 font-bold">State</th>
                    <th className="px-4 py-2.5 font-bold">Process</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                  {sockets.map((s, idx) => (
                    <tr key={`${s.proto}-${s.local_addr}-${idx}`} className="hover:bg-slate-50/80 dark:hover:bg-slate-800/40">
                      <td className="px-4 py-2 font-mono font-bold text-emerald-700 dark:text-emerald-400">{s.proto}</td>
                      <td className="px-4 py-2 font-mono font-bold text-slate-900 dark:text-white">{s.port || '-'}</td>
                      <td className="px-4 py-2 font-mono text-slate-600 dark:text-slate-300">{s.local_addr}</td>
                      <td className="px-4 py-2 text-slate-500">{s.state}</td>
                      <td className="px-4 py-2 font-mono text-slate-700 dark:text-slate-200">{s.process || '-'}</td>
                    </tr>
                  ))}
                  {sockets.length === 0 && (
                    <tr>
                      <td colSpan={5} className="px-4 py-8 text-center text-slate-400">
                        No listening sockets reported (requires Linux ss utility).
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>
        )}
      </div>

      {/* Kill Process Confirmation Modal */}
      {killTarget && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="w-full max-w-md rounded-2xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-2xl p-5 space-y-4">
            <div className="flex items-start justify-between gap-3">
              <div className="flex items-center gap-2.5">
                <div className="w-9 h-9 rounded-xl bg-rose-100 dark:bg-rose-950/60 flex items-center justify-center text-rose-600">
                  <Skull className="w-5 h-5" />
                </div>
                <div>
                  <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">Terminate Process?</h3>
                  <p className="text-xs text-slate-500">PID {killTarget.pid} · User: {killTarget.user}</p>
                </div>
              </div>
              <button onClick={() => setKillTarget(null)} className="text-slate-400 hover:text-slate-600 cursor-pointer">
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="p-3 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 font-mono text-[11px] text-slate-700 dark:text-slate-300 break-all">
              {killTarget.command}
            </div>

            <div className="flex items-center justify-end gap-2 pt-1">
              <button
                onClick={() => setKillTarget(null)}
                disabled={killing}
                className="px-3.5 py-2 rounded-lg text-xs font-semibold bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 cursor-pointer"
              >
                Cancel
              </button>
              <button
                onClick={() => handleKillProcess('TERM')}
                disabled={killing}
                className="px-3.5 py-2 rounded-lg text-xs font-bold bg-amber-500 hover:bg-amber-600 text-white cursor-pointer"
              >
                Graceful (SIGTERM)
              </button>
              <button
                onClick={() => handleKillProcess('KILL')}
                disabled={killing}
                className="px-3.5 py-2 rounded-lg text-xs font-bold bg-rose-600 hover:bg-rose-700 text-white cursor-pointer"
              >
                Force (SIGKILL)
              </button>
            </div>
          </div>
        </div>
      )}
    </DashboardShell>
  );
}
