'use client';

import React, { useState, useEffect, useCallback } from 'react';
import {
  Layers,
  Plus,
  RefreshCw,
  RotateCw,
  Trash2,
  ExternalLink,
  CheckCircle2,
  XCircle,
  Globe,
  X,
} from 'lucide-react';
import { DashboardShell } from '@/components/DashboardShell';
import { apiFetch } from '@/lib/api';

interface RuntimeBinaryStatus {
  name: string;
  installed: boolean;
  version: string;
}

interface RuntimeApp {
  id: string;
  domain: string;
  runtime: string;
  port: number;
  upstream_url: string;
  directory?: string;
  start_command?: string;
  websocket_enabled: boolean;
  supervisor_managed: boolean;
  supervisor_name?: string;
  online: boolean;
  created_at: string;
}

export default function RuntimesPage() {
  const [runtimes, setRuntimes] = useState<RuntimeBinaryStatus[]>([]);
  const [apps, setApps] = useState<RuntimeApp[]>([]);
  const [filter, setFilter] = useState<'all' | 'nodejs' | 'python' | 'go' | 'java' | 'proxy'>('all');
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [toast, setToast] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  // Deploy Modal
  const [showModal, setShowModal] = useState(false);
  const [domain, setDomain] = useState('');
  const [runtime, setRuntime] = useState<'nodejs' | 'python' | 'go' | 'java' | 'proxy'>('nodejs');
  const [port, setPort] = useState(3000);
  const [upstreamUrl, setUpstreamUrl] = useState('');
  const [directory, setDirectory] = useState('/var/www/app');
  const [startCommand, setStartCommand] = useState('npm run start');
  const [websocketEnabled, setWebsocketEnabled] = useState(true);
  const [createSupervisor, setCreateSupervisor] = useState(true);
  const [deploying, setDeploying] = useState(false);

  const fetchOverview = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiFetch<{
        runtimes: RuntimeBinaryStatus[];
        apps: RuntimeApp[];
      }>('/api/v1/runtimes/overview');
      if (res.success && res.data) {
        setRuntimes(res.data.runtimes || []);
        setApps(res.data.apps || []);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchOverview();
  }, [fetchOverview]);

  const applyPreset = (rt: 'nodejs' | 'python' | 'go' | 'java' | 'proxy') => {
    setRuntime(rt);
    if (rt === 'nodejs') {
      setPort(3000);
      setStartCommand('npm run start');
      setCreateSupervisor(true);
      setUpstreamUrl('');
    } else if (rt === 'python') {
      setPort(8000);
      setStartCommand('/var/www/app/venv/bin/gunicorn -w 4 -b 127.0.0.1:8000 app:app');
      setCreateSupervisor(true);
      setUpstreamUrl('');
    } else if (rt === 'go') {
      setPort(8081);
      setStartCommand('/var/www/app/server');
      setCreateSupervisor(true);
      setUpstreamUrl('');
    } else if (rt === 'java') {
      setPort(8082);
      setStartCommand('java -jar app.jar');
      setCreateSupervisor(true);
      setUpstreamUrl('');
    } else {
      setPort(0);
      setStartCommand('');
      setCreateSupervisor(false);
      setUpstreamUrl('http://127.0.0.1:5678');
    }
  };

  const handleDeploy = async (e: React.FormEvent) => {
    e.preventDefault();
    setDeploying(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/runtimes/apps', {
        method: 'POST',
        body: JSON.stringify({
          domain: domain.trim(),
          runtime,
          port,
          upstream_url: upstreamUrl.trim(),
          directory: directory.trim(),
          start_command: startCommand.trim(),
          websocket_enabled: websocketEnabled,
          create_supervisor: createSupervisor,
        }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'App deployed' });
        setShowModal(false);
        setDomain('');
        fetchOverview();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Deployment failed' });
      }
    } finally {
      setDeploying(false);
    }
  };

  const handleRestart = async (app: RuntimeApp) => {
    setBusyId(app.id);
    try {
      const res = await apiFetch<{ message?: string }>(`/api/v1/runtimes/apps/${app.id}/restart`, { method: 'POST' });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'Restarted' });
        fetchOverview();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Restart failed' });
      }
    } finally {
      setBusyId(null);
    }
  };

  const handleDelete = async (app: RuntimeApp) => {
    if (!window.confirm(`Remove Nginx reverse proxy & runtime config for ${app.domain}?`)) return;
    setBusyId(app.id);
    try {
      const res = await apiFetch<{ message?: string }>(`/api/v1/runtimes/apps/${app.id}`, { method: 'DELETE' });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'Removed' });
        fetchOverview();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Delete failed' });
      }
    } finally {
      setBusyId(null);
    }
  };

  const filteredApps = filter === 'all' ? apps : apps.filter((a) => a.runtime === filter);

  return (
    <DashboardShell>
      <div className="space-y-4">
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-emerald-100 dark:bg-emerald-950/60 flex items-center justify-center text-emerald-600 dark:text-emerald-400">
              <Layers className="w-5 h-5" />
            </div>
            <div>
              <h1 className="text-base sm:text-lg font-extrabold text-slate-900 dark:text-white flex items-center gap-2">
                Multi-Runtime Apps &amp; Reverse Proxy
                <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-emerald-100 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800">
                  NODE · PYTHON · GO · PROXY
                </span>
              </h1>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                1-click Nginx Reverse Proxy + WebSocket + Supervisor daemon deployment for modern non-PHP applications
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <button
              onClick={fetchOverview}
              className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700 flex items-center gap-1.5 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              Refresh
            </button>
            <button
              onClick={() => setShowModal(true)}
              className="px-3.5 py-1.5 rounded-lg text-xs font-bold bg-[#16A34A] hover:bg-[#15803D] text-white flex items-center gap-1.5 cursor-pointer shadow-xs"
            >
              <Plus className="w-4 h-4" />
              Deploy App / Proxy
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

        {/* Installed Runtimes Strip */}
        <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2.5">
          {runtimes.map((rt) => (
            <div
              key={rt.name}
              className="p-3 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800"
            >
              <div className="flex items-center justify-between">
                <span className="text-xs font-bold text-slate-800 dark:text-slate-100">{rt.name}</span>
                {rt.installed ? (
                  <CheckCircle2 className="w-3.5 h-3.5 text-emerald-500" />
                ) : (
                  <XCircle className="w-3.5 h-3.5 text-slate-400" />
                )}
              </div>
              <div className="text-[10px] font-mono text-slate-500 mt-1 truncate" title={rt.version}>
                {rt.installed ? rt.version || 'Installed' : 'Not installed'}
              </div>
            </div>
          ))}
        </div>

        {/* Filter Tabs */}
        <div className="flex flex-wrap items-center gap-1.5 border-b border-slate-200 dark:border-slate-800 pb-2">
          {(['all', 'nodejs', 'python', 'go', 'java', 'proxy'] as const).map((tab) => (
            <button
              key={tab}
              onClick={() => setFilter(tab)}
              className={`px-3 py-1.5 rounded-lg text-xs font-bold uppercase cursor-pointer transition ${
                filter === tab
                  ? 'bg-[#16A34A] text-white'
                  : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
            >
              {tab === 'proxy' ? 'Reverse Proxy' : tab}
            </button>
          ))}
        </div>

        {/* Deployed Apps Table */}
        <div className="rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 overflow-hidden shadow-sm">
          <div className="overflow-x-auto">
            <table className="w-full text-xs text-left">
              <thead className="bg-slate-50 dark:bg-slate-900/70 text-slate-500 border-b border-slate-200 dark:border-slate-800">
                <tr>
                  <th className="px-4 py-3 font-bold">Domain</th>
                  <th className="px-4 py-3 font-bold">Runtime</th>
                  <th className="px-4 py-3 font-bold">Upstream Target</th>
                  <th className="px-4 py-3 font-bold">Port Health</th>
                  <th className="px-4 py-3 font-bold">Daemon</th>
                  <th className="px-4 py-3 font-bold text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {filteredApps.map((app) => (
                  <tr key={app.id} className="hover:bg-slate-50/70 dark:hover:bg-slate-800/40">
                    <td className="px-4 py-3">
                      <a
                        href={`http://${app.domain}`}
                        target="_blank"
                        rel="noreferrer"
                        className="font-bold text-slate-900 dark:text-white hover:text-emerald-600 inline-flex items-center gap-1"
                      >
                        <Globe className="w-3.5 h-3.5 text-emerald-600" />
                        {app.domain}
                        <ExternalLink className="w-3 h-3 text-slate-400" />
                      </a>
                    </td>
                    <td className="px-4 py-3">
                      <span className="px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 font-mono font-bold uppercase text-[10px]">
                        {app.runtime}
                      </span>
                    </td>
                    <td className="px-4 py-3 font-mono text-slate-600 dark:text-slate-300">
                      {app.upstream_url}
                      {app.websocket_enabled && (
                        <span className="ml-1.5 px-1.5 py-0.5 rounded bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 text-[10px] font-sans font-bold">
                          WS
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      <span
                        className={`inline-flex items-center gap-1.5 font-bold ${
                          app.online ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'
                        }`}
                      >
                        <span className={`w-2 h-2 rounded-full ${app.online ? 'bg-emerald-500' : 'bg-amber-500'}`} />
                        {app.online ? 'Listening' : 'Offline'}
                      </span>
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-slate-500">
                      {app.supervisor_managed ? app.supervisor_name : 'External / Proxy'}
                    </td>
                    <td className="px-4 py-3 text-right whitespace-nowrap">
                      <div className="inline-flex items-center gap-1.5">
                        {app.supervisor_managed && (
                          <button
                            onClick={() => handleRestart(app)}
                            disabled={busyId === app.id}
                            title="Restart Daemon"
                            className="p-1.5 rounded-lg bg-sky-50 dark:bg-sky-950/50 text-sky-600 hover:bg-sky-600 hover:text-white cursor-pointer"
                          >
                            <RotateCw className="w-3.5 h-3.5" />
                          </button>
                        )}
                        <button
                          onClick={() => handleDelete(app)}
                          disabled={busyId === app.id}
                          title="Delete"
                          className="p-1.5 rounded-lg bg-rose-50 dark:bg-rose-950/50 text-rose-600 hover:bg-rose-600 hover:text-white cursor-pointer"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
                {filteredApps.length === 0 && (
                  <tr>
                    <td colSpan={6} className="px-4 py-10 text-center text-slate-400">
                      No runtime apps deployed yet. Click &quot;Deploy App / Proxy&quot; to publish a Node.js, Python, Go, or Reverse Proxy app.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      {/* Deploy Modal */}
      {showModal && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="w-full max-w-lg rounded-2xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-2xl p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">Deploy Multi-Runtime App / Reverse Proxy</h3>
              <button onClick={() => setShowModal(false)} className="text-slate-400 hover:text-slate-600 cursor-pointer">
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="flex flex-wrap gap-1.5">
              {(['nodejs', 'python', 'go', 'java', 'proxy'] as const).map((rt) => (
                <button
                  key={rt}
                  type="button"
                  onClick={() => applyPreset(rt)}
                  className={`px-3 py-1 rounded-lg text-xs font-bold uppercase cursor-pointer ${
                    runtime === rt ? 'bg-[#16A34A] text-white' : 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200'
                  }`}
                >
                  {rt === 'proxy' ? 'Reverse Proxy' : rt}
                </button>
              ))}
            </div>

            <form onSubmit={handleDeploy} className="space-y-3 text-xs">
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block font-bold mb-1">Domain</label>
                  <input
                    required
                    value={domain}
                    onChange={(e) => setDomain(e.target.value)}
                    placeholder="api.example.com"
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                  />
                </div>
                {runtime !== 'proxy' ? (
                  <div>
                    <label className="block font-bold mb-1">Local App Port</label>
                    <input
                      type="number"
                      min={1024}
                      max={65535}
                      required
                      value={port}
                      onChange={(e) => setPort(Number(e.target.value))}
                      className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                    />
                  </div>
                ) : (
                  <div>
                    <label className="block font-bold mb-1">Upstream URL</label>
                    <input
                      required
                      value={upstreamUrl}
                      onChange={(e) => setUpstreamUrl(e.target.value)}
                      placeholder="http://127.0.0.1:5678"
                      className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                    />
                  </div>
                )}
              </div>

              {runtime !== 'proxy' && (
                <>
                  <div>
                    <label className="block font-bold mb-1">App Directory</label>
                    <input
                      value={directory}
                      onChange={(e) => setDirectory(e.target.value)}
                      className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                    />
                  </div>
                  <div>
                    <label className="block font-bold mb-1">Start Command (for Supervisor)</label>
                    <input
                      value={startCommand}
                      onChange={(e) => setStartCommand(e.target.value)}
                      className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                    />
                  </div>
                </>
              )}

              <div className="flex flex-wrap gap-4 pt-1">
                <label className="flex items-center gap-2 cursor-pointer">
                  <input type="checkbox" checked={websocketEnabled} onChange={(e) => setWebsocketEnabled(e.target.checked)} className="accent-emerald-600" />
                  <span className="font-semibold">Enable WebSocket Upgrade Headers</span>
                </label>
                {runtime !== 'proxy' && (
                  <label className="flex items-center gap-2 cursor-pointer">
                    <input type="checkbox" checked={createSupervisor} onChange={(e) => setCreateSupervisor(e.target.checked)} className="accent-emerald-600" />
                    <span className="font-semibold">Auto-Manage via Supervisor Daemon</span>
                  </label>
                )}
              </div>

              <div className="flex justify-end gap-2 pt-2">
                <button type="button" onClick={() => setShowModal(false)} className="px-4 py-2 rounded-lg bg-slate-100 dark:bg-slate-800 font-semibold cursor-pointer">
                  Cancel
                </button>
                <button type="submit" disabled={deploying} className="px-4 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white font-bold cursor-pointer disabled:opacity-50">
                  {deploying ? 'Deploying...' : 'Deploy Now'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </DashboardShell>
  );
}
