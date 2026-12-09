'use client';

import React, { useState, useEffect, useCallback } from 'react';
import {
  Cloud,
  Play,
  RefreshCw,
  Plus,
  Trash2,
  CheckCircle2,
  AlertTriangle,
  HardDrive,
  Save,
  PlugZap,
  X,
} from 'lucide-react';
import { DashboardShell } from '@/components/DashboardShell';
import { apiFetch } from '@/lib/api';

interface LocalBackupSnapshot {
  date: string;
  path: string;
  size_human: string;
  db_count: number;
  has_configs: boolean;
  has_websites: boolean;
}

export default function CloudBackupsPage() {
  const [loading, setLoading] = useState(true);
  const [rcloneInstalled, setRcloneInstalled] = useState(false);
  const [rcloneVersion, setRcloneVersion] = useState('');
  const [remotes, setRemotes] = useState<string[]>([]);
  const [activeRemote, setActiveRemote] = useState('');
  const [retentionDays, setRetentionDays] = useState(7);
  const [backupRunning, setBackupRunning] = useState(false);
  const [snapshots, setSnapshots] = useState<LocalBackupSnapshot[]>([]);
  const [recentLogs, setRecentLogs] = useState<string[]>([]);
  const [toast, setToast] = useState<{ type: 'success' | 'error'; text: string } | null>(null);
  const [busy, setBusy] = useState(false);

  // Add Remote Modal
  const [showModal, setShowModal] = useState(false);
  const [provider, setProvider] = useState<'r2' | 's3' | 'b2' | 'sftp'>('r2');
  const [remoteName, setRemoteName] = useState('r2');
  const [accessKey, setAccessKey] = useState('');
  const [secretKey, setSecretKey] = useState('');
  const [endpoint, setEndpoint] = useState('');
  const [region, setRegion] = useState('us-east-1');
  const [sftpHost, setSftpHost] = useState('');
  const [sftpUser, setSftpUser] = useState('');
  const [sftpPass, setSftpPass] = useState('');
  const [sftpPort, setSftpPort] = useState('22');
  const [bucket, setBucket] = useState('hostvra-backups');
  const [activateOnSave, setActivateOnSave] = useState(true);

  const fetchStatus = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiFetch<{
        rclone_installed: boolean;
        rclone_version: string;
        remotes: string[];
        active_remote: string;
        retention_days: number;
        backup_running: boolean;
        snapshots: LocalBackupSnapshot[];
        recent_logs: string[];
      }>('/api/v1/cloud-backups/status');
      if (res.success && res.data) {
        setRcloneInstalled(res.data.rclone_installed);
        setRcloneVersion(res.data.rclone_version || '');
        setRemotes(res.data.remotes || []);
        setActiveRemote(res.data.active_remote || '');
        setRetentionDays(res.data.retention_days || 7);
        setBackupRunning(Boolean(res.data.backup_running));
        setSnapshots(res.data.snapshots || []);
        setRecentLogs(res.data.recent_logs || []);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchStatus();
  }, [fetchStatus]);

  const handleRunBackupNow = async () => {
    setBusy(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/cloud-backups/run', { method: 'POST' });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'Backup started' });
        fetchStatus();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to start backup' });
      }
    } finally {
      setBusy(false);
    }
  };

  const handleSavePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/cloud-backups/policy', {
        method: 'PUT',
        body: JSON.stringify({
          active_remote: activeRemote,
          retention_days: retentionDays,
        }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'Policy updated' });
        fetchStatus();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to save policy' });
      }
    } finally {
      setBusy(false);
    }
  };

  const handleCreateRemote = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/cloud-backups/remotes', {
        method: 'POST',
        body: JSON.stringify({
          name: remoteName,
          provider,
          access_key: accessKey,
          secret_key: secretKey,
          endpoint,
          region,
          host: sftpHost,
          user: sftpUser,
          password: sftpPass,
          port: sftpPort,
          bucket,
          activate: activateOnSave,
        }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'Cloud remote saved' });
        setShowModal(false);
        setAccessKey('');
        setSecretKey('');
        setSftpPass('');
        fetchStatus();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to configure remote' });
      }
    } finally {
      setBusy(false);
    }
  };

  const handleTestRemote = async (name: string) => {
    setBusy(true);
    try {
      const res = await apiFetch<{ message?: string }>(`/api/v1/cloud-backups/remotes/${encodeURIComponent(name)}/test`, {
        method: 'POST',
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || `Remote ${name} OK` });
      } else {
        setToast({ type: 'error', text: res.error?.message || `Remote ${name} test failed` });
      }
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteRemote = async (name: string) => {
    if (!window.confirm(`Remove Rclone cloud remote "${name}"?`)) return;
    setBusy(true);
    try {
      const res = await apiFetch<{ message?: string }>(`/api/v1/cloud-backups/remotes/${encodeURIComponent(name)}`, {
        method: 'DELETE',
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || `Removed ${name}` });
        fetchStatus();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Delete failed' });
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <DashboardShell>
      <div className="space-y-4">
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-sky-100 dark:bg-sky-950/60 flex items-center justify-center text-sky-600 dark:text-sky-400">
              <Cloud className="w-5 h-5" />
            </div>
            <div>
              <h1 className="text-base sm:text-lg font-extrabold text-slate-900 dark:text-white flex items-center gap-2">
                Cloud Offsite Backup &amp; Rclone Sync
                <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-sky-100 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800">
                  ZERO DATA LOSS
                </span>
              </h1>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Connect Cloudflare R2, AWS S3, Backblaze B2, or SFTP for automated 03:00 AM daily DB + Website + Config offsite sync
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              onClick={fetchStatus}
              className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700 flex items-center gap-1.5 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              Refresh
            </button>
            <button
              onClick={() => setShowModal(true)}
              className="px-3 py-1.5 rounded-lg text-xs font-bold bg-sky-600 hover:bg-sky-700 text-white flex items-center gap-1.5 cursor-pointer"
            >
              <Plus className="w-4 h-4" />
              Add Cloud Remote
            </button>
            <button
              onClick={handleRunBackupNow}
              disabled={busy || backupRunning}
              className="px-3.5 py-1.5 rounded-lg text-xs font-bold bg-[#16A34A] hover:bg-[#15803D] text-white flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
            >
              <Play className="w-3.5 h-3.5" />
              {backupRunning ? 'Backup Running...' : 'Run Full Backup Now'}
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
            <div className="text-xs text-slate-500 font-semibold">Rclone Engine</div>
            <div className="mt-1.5 text-sm font-extrabold text-slate-900 dark:text-white flex items-center gap-1.5">
              {rcloneInstalled ? (
                <>
                  <CheckCircle2 className="w-4 h-4 text-emerald-500" /> Ready
                </>
              ) : (
                <>
                  <AlertTriangle className="w-4 h-4 text-amber-500" /> Not Installed
                </>
              )}
            </div>
            <div className="text-[10px] font-mono text-slate-400 mt-0.5 truncate">{rcloneVersion || 'apt install rclone'}</div>
          </div>
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Configured Remotes</div>
            <div className="mt-1 text-2xl font-extrabold font-mono text-slate-900 dark:text-white">{remotes.length}</div>
          </div>
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Local Snapshots</div>
            <div className="mt-1 text-2xl font-extrabold font-mono text-emerald-600 dark:text-emerald-400">{snapshots.length}</div>
          </div>
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Retention Policy</div>
            <div className="mt-1 text-2xl font-extrabold font-mono text-sky-600 dark:text-sky-400">{retentionDays} Days</div>
          </div>
        </div>

        {/* Policy + Remotes */}
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          <form
            onSubmit={handleSavePolicy}
            className="lg:col-span-6 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 space-y-3 text-xs"
          >
            <div className="font-extrabold text-sm text-slate-900 dark:text-white">Active Offsite Sync Policy (/etc/hostvra/backup.env)</div>
            <div>
              <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">Active Rclone Target (remote:bucket)</label>
              <input
                value={activeRemote}
                onChange={(e) => setActiveRemote(e.target.value)}
                placeholder="e.g. r2:hostvra-backups (leave blank for local-only)"
                className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
              />
            </div>
            <div>
              <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">Local Retention (Days)</label>
              <input
                type="number"
                min={1}
                max={90}
                value={retentionDays}
                onChange={(e) => setRetentionDays(Number(e.target.value))}
                className="w-32 px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
              />
            </div>
            <button
              type="submit"
              disabled={busy}
              className="px-4 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white font-bold flex items-center gap-1.5 cursor-pointer"
            >
              <Save className="w-3.5 h-3.5" />
              Save Backup Policy
            </button>
          </form>

          <div className="lg:col-span-6 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 space-y-3">
            <div className="font-extrabold text-sm text-slate-900 dark:text-white">Configured Rclone Remotes</div>
            {remotes.length === 0 ? (
              <div className="text-xs text-slate-400 py-4">
                No cloud remotes configured yet. Click &quot;Add Cloud Remote&quot; to connect Cloudflare R2, AWS S3, Backblaze B2, or SFTP.
              </div>
            ) : (
              <div className="space-y-2">
                {remotes.map((rem) => (
                  <div
                    key={rem}
                    className="flex items-center justify-between p-3 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800"
                  >
                    <div className="font-mono font-bold text-xs text-slate-800 dark:text-slate-100">{rem}:</div>
                    <div className="flex items-center gap-2">
                      <button
                        onClick={() => handleTestRemote(rem)}
                        disabled={busy}
                        className="px-2.5 py-1 rounded-lg bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 hover:bg-sky-600 hover:text-white text-[11px] font-bold flex items-center gap-1 cursor-pointer"
                      >
                        <PlugZap className="w-3 h-3" />
                        Test
                      </button>
                      <button
                        onClick={() => handleDeleteRemote(rem)}
                        disabled={busy}
                        className="px-2.5 py-1 rounded-lg bg-rose-50 dark:bg-rose-950/50 text-rose-600 hover:bg-rose-600 hover:text-white text-[11px] font-bold flex items-center gap-1 cursor-pointer"
                      >
                        <Trash2 className="w-3 h-3" />
                        Delete
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>

        {/* Local Snapshots Table */}
        <div className="rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 overflow-hidden">
          <div className="p-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center gap-2 text-xs font-extrabold text-slate-900 dark:text-white">
            <HardDrive className="w-4 h-4 text-emerald-600" />
            Local Daily Snapshots (/var/backups/hostvra)
          </div>
          <table className="w-full text-xs text-left">
            <thead className="bg-slate-50 dark:bg-slate-900 text-slate-500 border-b border-slate-200 dark:border-slate-800">
              <tr>
                <th className="px-4 py-2.5 font-bold">Date</th>
                <th className="px-4 py-2.5 font-bold">Size</th>
                <th className="px-4 py-2.5 font-bold">Databases</th>
                <th className="px-4 py-2.5 font-bold">Configs &amp; SSL</th>
                <th className="px-4 py-2.5 font-bold">Websites</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {snapshots.map((s) => (
                <tr key={s.date}>
                  <td className="px-4 py-2.5 font-mono font-bold text-slate-900 dark:text-white">{s.date}</td>
                  <td className="px-4 py-2.5 font-mono text-emerald-700 dark:text-emerald-400">{s.size_human}</td>
                  <td className="px-4 py-2.5 font-mono">{s.db_count} DB dumps</td>
                  <td className="px-4 py-2.5">{s.has_configs ? 'Included' : 'Missing'}</td>
                  <td className="px-4 py-2.5">{s.has_websites ? 'Included' : 'Missing'}</td>
                </tr>
              ))}
              {snapshots.length === 0 && (
                <tr>
                  <td colSpan={5} className="px-4 py-6 text-center text-slate-400">
                    No local backup snapshots yet. Click &quot;Run Full Backup Now&quot; to create your first snapshot.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>

        {/* Recent Backup Log */}
        <div className="rounded-xl bg-[#0b101b] border border-slate-800 p-4 font-mono text-[11px] text-slate-300 max-h-56 overflow-auto">
          <div className="text-slate-400 font-bold mb-2">/var/log/hostvra-backup.log</div>
          {recentLogs.length ? recentLogs.join('\n') : 'No backup log entries yet.'}
        </div>
      </div>

      {/* Add Remote Modal */}
      {showModal && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="w-full max-w-lg rounded-2xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-2xl p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">Connect Cloud Backup Provider</h3>
              <button onClick={() => setShowModal(false)} className="text-slate-400 hover:text-slate-600 cursor-pointer">
                <X className="w-4 h-4" />
              </button>
            </div>

            <form onSubmit={handleCreateRemote} className="space-y-3 text-xs">
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block font-bold mb-1">Provider</label>
                  <select
                    value={provider}
                    onChange={(e) => {
                      const val = e.target.value as 'r2' | 's3' | 'b2' | 'sftp';
                      setProvider(val);
                      setRemoteName(val);
                    }}
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-semibold"
                  >
                    <option value="r2">Cloudflare R2 (Recommended)</option>
                    <option value="s3">AWS S3 / Wasabi / MinIO</option>
                    <option value="b2">Backblaze B2</option>
                    <option value="sftp">Remote SFTP Server</option>
                  </select>
                </div>
                <div>
                  <label className="block font-bold mb-1">Remote Name</label>
                  <input
                    required
                    value={remoteName}
                    onChange={(e) => setRemoteName(e.target.value)}
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                  />
                </div>
              </div>

              {provider !== 'sftp' ? (
                <>
                  <div className="grid grid-cols-2 gap-3">
                    <div>
                      <label className="block font-bold mb-1">{provider === 'b2' ? 'Account ID' : 'Access Key ID'}</label>
                      <input
                        required
                        value={accessKey}
                        onChange={(e) => setAccessKey(e.target.value)}
                        className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                      />
                    </div>
                    <div>
                      <label className="block font-bold mb-1">{provider === 'b2' ? 'Application Key' : 'Secret Access Key'}</label>
                      <input
                        required
                        type="password"
                        value={secretKey}
                        onChange={(e) => setSecretKey(e.target.value)}
                        className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                      />
                    </div>
                  </div>
                  {(provider === 'r2' || provider === 's3') && (
                    <div className="grid grid-cols-2 gap-3">
                      <div>
                        <label className="block font-bold mb-1">Endpoint URL</label>
                        <input
                          required={provider === 'r2'}
                          value={endpoint}
                          onChange={(e) => setEndpoint(e.target.value)}
                          placeholder="https://<account>.r2.cloudflarestorage.com"
                          className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                        />
                      </div>
                      <div>
                        <label className="block font-bold mb-1">Bucket Name</label>
                        <input
                          required
                          value={bucket}
                          onChange={(e) => setBucket(e.target.value)}
                          className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                        />
                      </div>
                    </div>
                  )}
                  {provider === 's3' && (
                    <div>
                      <label className="block font-bold mb-1">Region</label>
                      <input
                        value={region}
                        onChange={(e) => setRegion(e.target.value)}
                        className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                      />
                    </div>
                  )}
                </>
              ) : (
                <div className="grid grid-cols-2 gap-3">
                  <div>
                    <label className="block font-bold mb-1">SFTP Host</label>
                    <input required value={sftpHost} onChange={(e) => setSftpHost(e.target.value)} className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono" />
                  </div>
                  <div>
                    <label className="block font-bold mb-1">Port</label>
                    <input value={sftpPort} onChange={(e) => setSftpPort(e.target.value)} className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono" />
                  </div>
                  <div>
                    <label className="block font-bold mb-1">Username</label>
                    <input required value={sftpUser} onChange={(e) => setSftpUser(e.target.value)} className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono" />
                  </div>
                  <div>
                    <label className="block font-bold mb-1">Password</label>
                    <input type="password" value={sftpPass} onChange={(e) => setSftpPass(e.target.value)} className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono" />
                  </div>
                </div>
              )}

              <label className="flex items-center gap-2 pt-1 cursor-pointer">
                <input type="checkbox" checked={activateOnSave} onChange={(e) => setActivateOnSave(e.target.checked)} className="accent-emerald-600" />
                <span className="font-semibold">Set as active daily 03:00 AM offsite sync target immediately</span>
              </label>

              <div className="flex justify-end gap-2 pt-2">
                <button type="button" onClick={() => setShowModal(false)} className="px-4 py-2 rounded-lg bg-slate-100 dark:bg-slate-800 font-semibold cursor-pointer">
                  Cancel
                </button>
                <button type="submit" disabled={busy} className="px-4 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white font-bold cursor-pointer disabled:opacity-50">
                  {busy ? 'Saving...' : 'Save Cloud Remote'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </DashboardShell>
  );
}
