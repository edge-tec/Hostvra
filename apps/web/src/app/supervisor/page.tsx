'use client';

import React, { useState, useEffect, useCallback } from 'react';
import {
  Cpu,
  Play,
  Square,
  RotateCw,
  Trash2,
  Plus,
  FileText,
  RefreshCw,
  CheckCircle2,
  AlertTriangle,
  X,
} from 'lucide-react';
import { DashboardShell } from '@/components/DashboardShell';
import { apiFetch } from '@/lib/api';

interface SupervisorProgram {
  name: string;
  state: string;
  pid: number;
  uptime: string;
  description: string;
  command?: string;
  directory?: string;
  user?: string;
  numprocs?: number;
  log_file?: string;
}

const PRESETS = [
  {
    label: 'Laravel Queue',
    name: 'laravel-queue',
    command: 'php artisan queue:work --sleep=3 --tries=3',
    directory: '/var/www/example.com/public_html',
    user: 'www-data',
    numprocs: 2,
  },
  {
    label: 'Node.js App',
    name: 'node-worker',
    command: '/usr/bin/node server.js',
    directory: '/var/www/app',
    user: 'www-data',
    numprocs: 1,
  },
  {
    label: 'Python Gunicorn',
    name: 'python-api',
    command: '/var/www/api/venv/bin/gunicorn -w 4 -b 127.0.0.1:8000 app:app',
    directory: '/var/www/api',
    user: 'www-data',
    numprocs: 1,
  },
  {
    label: 'PHP Cron Loop',
    name: 'php-cron-daemon',
    command: '/bin/bash -c "while true; do php cron.php; sleep 60; done"',
    directory: '/var/www/site/public_html',
    user: 'www-data',
    numprocs: 1,
  },
];

export default function SupervisorPage() {
  const [installed, setInstalled] = useState(true);
  const [running, setRunning] = useState(true);
  const [programs, setPrograms] = useState<SupervisorProgram[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyName, setBusyName] = useState<string | null>(null);
  const [toast, setToast] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  // Add Worker Modal
  const [showAddModal, setShowAddModal] = useState(false);
  const [formName, setFormName] = useState('');
  const [formCommand, setFormCommand] = useState('');
  const [formDir, setFormDir] = useState('/var/www');
  const [formUser, setFormUser] = useState('www-data');
  const [formNumProcs, setFormNumProcs] = useState(1);
  const [creating, setCreating] = useState(false);

  // Logs Modal
  const [logModalProg, setLogModalProg] = useState<string | null>(null);
  const [logLines, setLogLines] = useState<string[]>([]);
  const [logFilePath, setLogFilePath] = useState('');
  const [loadingLogs, setLoadingLogs] = useState(false);

  const fetchPrograms = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiFetch<{
        installed: boolean;
        running: boolean;
        programs: SupervisorProgram[];
      }>('/api/v1/supervisor/programs');
      if (res.success && res.data) {
        setInstalled(res.data.installed);
        setRunning(res.data.running);
        setPrograms(res.data.programs || []);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchPrograms();
  }, [fetchPrograms]);

  const handleControl = async (name: string, action: 'start' | 'stop' | 'restart') => {
    setBusyName(name);
    try {
      const res = await apiFetch<{ output?: string }>(`/api/v1/supervisor/programs/${encodeURIComponent(name)}/${action}`, {
        method: 'POST',
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.output || `${name}: ${action} succeeded` });
        fetchPrograms();
      } else {
        setToast({ type: 'error', text: res.error?.message || `Failed to ${action} ${name}` });
      }
    } finally {
      setBusyName(null);
    }
  };

  const handleDelete = async (name: string) => {
    if (!window.confirm(`Stop and permanently remove Supervisor worker "${name}"?`)) return;
    setBusyName(name);
    try {
      const res = await apiFetch<{ message?: string }>(`/api/v1/supervisor/programs/${encodeURIComponent(name)}`, {
        method: 'DELETE',
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || `Removed ${name}` });
        fetchPrograms();
      } else {
        setToast({ type: 'error', text: res.error?.message || `Failed to remove ${name}` });
      }
    } finally {
      setBusyName(null);
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setCreating(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/supervisor/programs', {
        method: 'POST',
        body: JSON.stringify({
          name: formName,
          command: formCommand,
          directory: formDir,
          user: formUser,
          numprocs: formNumProcs,
          autostart: true,
          autorestart: true,
        }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || `Worker ${formName} created` });
        setShowAddModal(false);
        setFormName('');
        setFormCommand('');
        fetchPrograms();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to create worker' });
      }
    } finally {
      setCreating(false);
    }
  };

  const openLogs = async (name: string) => {
    setLogModalProg(name);
    setLoadingLogs(true);
    try {
      const res = await apiFetch<{ log_file: string; lines: string[] }>(
        `/api/v1/supervisor/programs/${encodeURIComponent(name)}/logs?lines=200`
      );
      if (res.success && res.data) {
        setLogFilePath(res.data.log_file || '');
        setLogLines(res.data.lines || []);
      }
    } finally {
      setLoadingLogs(false);
    }
  };

  const runningCount = programs.filter((p) => p.state === 'RUNNING').length;
  const issueCount = programs.filter((p) => p.state === 'FATAL' || p.state === 'BACKOFF').length;

  const badgeForState = (state: string) => {
    if (state === 'RUNNING') return 'bg-emerald-100 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800';
    if (state === 'FATAL' || state === 'BACKOFF') return 'bg-rose-100 dark:bg-rose-950/60 text-rose-700 dark:text-rose-300 border-rose-200 dark:border-rose-800';
    return 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 border-slate-200 dark:border-slate-700';
  };

  return (
    <DashboardShell>
      <div className="space-y-4">
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-purple-100 dark:bg-purple-950/60 flex items-center justify-center text-purple-600 dark:text-purple-400">
              <Cpu className="w-5 h-5" />
            </div>
            <div>
              <h1 className="text-base sm:text-lg font-extrabold text-slate-900 dark:text-white flex items-center gap-2">
                Supervisor Daemon Manager
                <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-purple-100 dark:bg-purple-950/60 text-purple-700 dark:text-purple-300 border border-purple-200 dark:border-purple-800">
                  WORKERS
                </span>
              </h1>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Manage persistent background workers for Laravel Queues, Node.js, Python, Go, and custom PHP daemons
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <button
              onClick={fetchPrograms}
              className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700 flex items-center gap-1.5 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              Refresh
            </button>
            <button
              onClick={() => setShowAddModal(true)}
              className="px-3.5 py-1.5 rounded-lg text-xs font-bold bg-[#16A34A] hover:bg-[#15803D] text-white flex items-center gap-1.5 cursor-pointer shadow-xs"
            >
              <Plus className="w-4 h-4" />
              Add Daemon Worker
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

        {/* KPI Cards */}
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Supervisord Engine</div>
            <div className="mt-1.5 text-sm font-extrabold text-slate-900 dark:text-white flex items-center gap-1.5">
              {installed && running ? (
                <>
                  <CheckCircle2 className="w-4 h-4 text-emerald-500" /> Active
                </>
              ) : (
                <>
                  <AlertTriangle className="w-4 h-4 text-amber-500" /> {installed ? 'Stopped' : 'Not Installed'}
                </>
              )}
            </div>
          </div>
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Total Daemons</div>
            <div className="mt-1 text-2xl font-extrabold font-mono text-slate-900 dark:text-white">{programs.length}</div>
          </div>
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Running</div>
            <div className="mt-1 text-2xl font-extrabold font-mono text-emerald-600 dark:text-emerald-400">{runningCount}</div>
          </div>
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Fatal / Backoff</div>
            <div className="mt-1 text-2xl font-extrabold font-mono text-rose-600 dark:text-rose-400">{issueCount}</div>
          </div>
        </div>

        {/* Programs Table */}
        <div className="rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-xs text-left">
              <thead className="bg-slate-50 dark:bg-slate-900/70 text-slate-600 dark:text-slate-400 border-b border-slate-200 dark:border-slate-800">
                <tr>
                  <th className="px-4 py-3 font-bold">Worker Name</th>
                  <th className="px-4 py-3 font-bold">Status</th>
                  <th className="px-4 py-3 font-bold">PID / Uptime</th>
                  <th className="px-4 py-3 font-bold">User</th>
                  <th className="px-4 py-3 font-bold">Command</th>
                  <th className="px-4 py-3 font-bold text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {programs.map((p) => (
                  <tr key={p.name} className="hover:bg-slate-50/70 dark:hover:bg-slate-800/40">
                    <td className="px-4 py-3 font-mono font-bold text-slate-900 dark:text-white">{p.name}</td>
                    <td className="px-4 py-3">
                      <span className={`px-2 py-0.5 rounded border text-[10px] font-bold ${badgeForState(p.state)}`}>
                        {p.state}
                      </span>
                    </td>
                    <td className="px-4 py-3 font-mono text-slate-600 dark:text-slate-300 whitespace-nowrap">
                      {p.pid > 0 ? `PID ${p.pid} · ${p.uptime}` : p.description || '-'}
                    </td>
                    <td className="px-4 py-3 text-slate-600 dark:text-slate-300">{p.user || 'www-data'}</td>
                    <td className="px-4 py-3 font-mono text-[11px] text-slate-600 dark:text-slate-300 max-w-xs truncate" title={p.command || p.description}>
                      {p.command || '-'}
                    </td>
                    <td className="px-4 py-3 text-right whitespace-nowrap">
                      <div className="inline-flex items-center gap-1.5">
                        {p.state !== 'RUNNING' ? (
                          <button
                            onClick={() => handleControl(p.name, 'start')}
                            disabled={busyName === p.name}
                            title="Start"
                            className="p-1.5 rounded-lg bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 hover:bg-emerald-600 hover:text-white transition cursor-pointer"
                          >
                            <Play className="w-3.5 h-3.5" />
                          </button>
                        ) : (
                          <button
                            onClick={() => handleControl(p.name, 'stop')}
                            disabled={busyName === p.name}
                            title="Stop"
                            className="p-1.5 rounded-lg bg-amber-50 dark:bg-amber-950/50 text-amber-600 hover:bg-amber-600 hover:text-white transition cursor-pointer"
                          >
                            <Square className="w-3.5 h-3.5" />
                          </button>
                        )}
                        <button
                          onClick={() => handleControl(p.name, 'restart')}
                          disabled={busyName === p.name}
                          title="Restart"
                          className="p-1.5 rounded-lg bg-sky-50 dark:bg-sky-950/50 text-sky-600 hover:bg-sky-600 hover:text-white transition cursor-pointer"
                        >
                          <RotateCw className="w-3.5 h-3.5" />
                        </button>
                        <button
                          onClick={() => openLogs(p.name)}
                          title="View Logs"
                          className="p-1.5 rounded-lg bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 hover:bg-slate-700 hover:text-white transition cursor-pointer"
                        >
                          <FileText className="w-3.5 h-3.5" />
                        </button>
                        <button
                          onClick={() => handleDelete(p.name)}
                          disabled={busyName === p.name}
                          title="Delete Worker"
                          className="p-1.5 rounded-lg bg-rose-50 dark:bg-rose-950/50 text-rose-600 hover:bg-rose-600 hover:text-white transition cursor-pointer"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
                {programs.length === 0 && (
                  <tr>
                    <td colSpan={6} className="px-4 py-10 text-center text-slate-400">
                      No Supervisor daemons configured yet. Click &quot;Add Daemon Worker&quot; to create one.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      {/* Add Daemon Modal */}
      {showAddModal && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="w-full max-w-lg rounded-2xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-2xl p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">Add Supervisor Background Worker</h3>
              <button onClick={() => setShowAddModal(false)} className="text-slate-400 hover:text-slate-600 cursor-pointer">
                <X className="w-4 h-4" />
              </button>
            </div>

            {/* Quick Presets */}
            <div className="flex flex-wrap gap-1.5">
              {PRESETS.map((pr) => (
                <button
                  key={pr.label}
                  type="button"
                  onClick={() => {
                    setFormName(pr.name);
                    setFormCommand(pr.command);
                    setFormDir(pr.directory);
                    setFormUser(pr.user);
                    setFormNumProcs(pr.numprocs);
                  }}
                  className="px-2.5 py-1 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-emerald-100 dark:hover:bg-emerald-950/60 text-[11px] font-semibold text-slate-700 dark:text-slate-200 cursor-pointer"
                >
                  + {pr.label}
                </button>
              ))}
            </div>

            <form onSubmit={handleCreate} className="space-y-3 text-xs">
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">Worker Name</label>
                  <input
                    required
                    value={formName}
                    onChange={(e) => setFormName(e.target.value)}
                    placeholder="e.g. laravel-queue"
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                  />
                </div>
                <div>
                  <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">Run User</label>
                  <input
                    required
                    value={formUser}
                    onChange={(e) => setFormUser(e.target.value)}
                    placeholder="www-data"
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                  />
                </div>
              </div>

              <div>
                <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">Command</label>
                <input
                  required
                  value={formCommand}
                  onChange={(e) => setFormCommand(e.target.value)}
                  placeholder="php artisan queue:work --sleep=3"
                  className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                />
              </div>

              <div className="grid grid-cols-3 gap-3">
                <div className="col-span-2">
                  <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">Working Directory</label>
                  <input
                    required
                    value={formDir}
                    onChange={(e) => setFormDir(e.target.value)}
                    placeholder="/var/www/app"
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                  />
                </div>
                <div>
                  <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">Processes</label>
                  <input
                    type="number"
                    min={1}
                    max={16}
                    value={formNumProcs}
                    onChange={(e) => setFormNumProcs(Number(e.target.value))}
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                  />
                </div>
              </div>

              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setShowAddModal(false)}
                  className="px-4 py-2 rounded-lg bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 font-semibold cursor-pointer"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={creating}
                  className="px-4 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white font-bold cursor-pointer disabled:opacity-50"
                >
                  {creating ? 'Creating...' : 'Create & Start Worker'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Worker Logs Modal */}
      {logModalProg && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="w-full max-w-3xl rounded-2xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-2xl overflow-hidden">
            <div className="p-4 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
              <div>
                <h3 className="text-sm font-extrabold text-slate-900 dark:text-white font-mono">
                  Logs: {logModalProg}
                </h3>
                <p className="text-[11px] font-mono text-slate-500">{logFilePath}</p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  onClick={() => openLogs(logModalProg)}
                  className="px-2.5 py-1 rounded-lg bg-slate-100 dark:bg-slate-800 text-xs font-semibold cursor-pointer"
                >
                  Refresh
                </button>
                <button onClick={() => setLogModalProg(null)} className="text-slate-400 hover:text-slate-600 cursor-pointer">
                  <X className="w-4 h-4" />
                </button>
              </div>
            </div>
            <div className="bg-[#0b101b] p-4 font-mono text-[11px] text-slate-200 max-h-[480px] overflow-auto whitespace-pre-wrap">
              {loadingLogs ? 'Loading logs...' : logLines.length ? logLines.join('\n') : 'No log output yet.'}
            </div>
          </div>
        </div>
      )}
    </DashboardShell>
  );
}
