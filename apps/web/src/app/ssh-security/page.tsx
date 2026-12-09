'use client';

import React, { useState, useEffect, useCallback } from 'react';
import {
  ShieldCheck,
  KeyRound,
  Lock,
  Unlock,
  RefreshCw,
  Save,
  Trash2,
  Plus,
  AlertTriangle,
  History,
  X,
} from 'lucide-react';
import { DashboardShell } from '@/components/DashboardShell';
import { apiFetch } from '@/lib/api';

interface SSHLoginEntry {
  user: string;
  tty: string;
  ip: string;
  detail: string;
}

interface SSHKeyEntry {
  index: number;
  type: string;
  preview: string;
  comment: string;
}

interface TamperTarget {
  site: string;
  path: string;
  exists: boolean;
  immutable: boolean;
}

export default function SSHSecurityPage() {
  const [activeTab, setActiveTab] = useState<'ssh' | 'keys' | 'tamper'>('ssh');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [toast, setToast] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  // SSH Config
  const [port, setPort] = useState(22);
  const [permitRoot, setPermitRoot] = useState<'yes' | 'prohibit-password' | 'no'>('yes');
  const [passwordAuth, setPasswordAuth] = useState(true);
  const [pubkeyAuth, setPubkeyAuth] = useState(true);
  const [maxAuthTries, setMaxAuthTries] = useState(4);
  const [recentLogins, setRecentLogins] = useState<SSHLoginEntry[]>([]);

  // SSH Keys
  const [keys, setKeys] = useState<SSHKeyEntry[]>([]);
  const [newKey, setNewKey] = useState('');

  // Tamper-Proof
  const [tamperTargets, setTamperTargets] = useState<TamperTarget[]>([]);
  const [customPath, setCustomPath] = useState('');
  const [busyPath, setBusyPath] = useState<string | null>(null);

  const fetchAll = useCallback(async () => {
    setLoading(true);
    try {
      const [cfgRes, keyRes, tamperRes] = await Promise.all([
        apiFetch<{
          port: number;
          permit_root_login: string;
          password_authentication: boolean;
          pubkey_authentication: boolean;
          max_auth_tries: number;
          recent_logins: SSHLoginEntry[];
        }>('/api/v1/security/ssh/config'),
        apiFetch<{ keys: SSHKeyEntry[] }>('/api/v1/security/ssh/keys'),
        apiFetch<{ targets: TamperTarget[] }>('/api/v1/security/tamper/status'),
      ]);

      if (cfgRes.success && cfgRes.data) {
        setPort(cfgRes.data.port || 22);
        const rl = cfgRes.data.permit_root_login;
        setPermitRoot(rl === 'no' || rl === 'prohibit-password' ? rl : 'yes');
        setPasswordAuth(Boolean(cfgRes.data.password_authentication));
        setPubkeyAuth(Boolean(cfgRes.data.pubkey_authentication));
        setMaxAuthTries(cfgRes.data.max_auth_tries || 4);
        setRecentLogins(cfgRes.data.recent_logins || []);
      }
      if (keyRes.success && keyRes.data) {
        setKeys(keyRes.data.keys || []);
      }
      if (tamperRes.success && tamperRes.data) {
        setTamperTargets(tamperRes.data.targets || []);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchAll();
  }, [fetchAll]);

  const handleSaveSSH = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/security/ssh/config', {
        method: 'PUT',
        body: JSON.stringify({
          port,
          permit_root_login: permitRoot,
          password_authentication: passwordAuth,
          pubkey_authentication: pubkeyAuth,
          max_auth_tries: maxAuthTries,
        }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'SSH settings saved' });
        fetchAll();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to update SSH config' });
      }
    } finally {
      setSaving(false);
    }
  };

  const handleAddKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newKey.trim()) return;
    setSaving(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/security/ssh/keys', {
        method: 'POST',
        body: JSON.stringify({ public_key: newKey.trim() }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'SSH key added' });
        setNewKey('');
        fetchAll();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to add SSH key' });
      }
    } finally {
      setSaving(false);
    }
  };

  const handleDeleteKey = async (index: number) => {
    if (!window.confirm('Remove this SSH public key from authorized_keys?')) return;
    const res = await apiFetch<{ message?: string }>(`/api/v1/security/ssh/keys/${index}`, {
      method: 'DELETE',
    });
    if (res.success) {
      setToast({ type: 'success', text: res.data?.message || 'Key removed' });
      fetchAll();
    } else {
      setToast({ type: 'error', text: res.error?.message || 'Failed to remove key' });
    }
  };

  const handleToggleTamper = async (targetPath: string, lock: boolean) => {
    setBusyPath(targetPath);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/security/tamper/toggle', {
        method: 'POST',
        body: JSON.stringify({ path: targetPath, lock }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'Tamper lock updated' });
        setCustomPath('');
        fetchAll();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to update tamper lock' });
      }
    } finally {
      setBusyPath(null);
    }
  };

  const lockedCount = tamperTargets.filter((t) => t.immutable).length;

  return (
    <DashboardShell>
      <div className="space-y-4">
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-emerald-100 dark:bg-emerald-950/60 flex items-center justify-center text-emerald-600 dark:text-emerald-400">
              <ShieldCheck className="w-5 h-5" />
            </div>
            <div>
              <h1 className="text-base sm:text-lg font-extrabold text-slate-900 dark:text-white flex items-center gap-2">
                SSH Hardening &amp; Website Tamper-Proof
                <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-emerald-100 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800">
                  HARDENED
                </span>
              </h1>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Lockout-safe SSH port/auth hardening, Authorized Keys manager, and kernel-level chattr +i file protection
              </p>
            </div>
          </div>

          <button
            onClick={fetchAll}
            className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700 flex items-center gap-1.5 cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            Refresh
          </button>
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
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-200 dark:border-slate-800 pb-2">
          <button
            onClick={() => setActiveTab('ssh')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 transition cursor-pointer ${
              activeTab === 'ssh'
                ? 'bg-[#16A34A] text-white'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <ShieldCheck className="w-3.5 h-3.5" />
            SSH Hardening (Port {port})
          </button>
          <button
            onClick={() => setActiveTab('keys')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 transition cursor-pointer ${
              activeTab === 'keys'
                ? 'bg-[#16A34A] text-white'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <KeyRound className="w-3.5 h-3.5" />
            Authorized Keys ({keys.length})
          </button>
          <button
            onClick={() => setActiveTab('tamper')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 transition cursor-pointer ${
              activeTab === 'tamper'
                ? 'bg-[#16A34A] text-white'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <Lock className="w-3.5 h-3.5" />
            Website Tamper-Proof ({lockedCount}/{tamperTargets.length} Locked)
          </button>
        </div>

        {/* TAB 1: SSH Hardening + Recent Logins */}
        {activeTab === 'ssh' && (
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
            <form
              onSubmit={handleSaveSSH}
              className="lg:col-span-6 p-5 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 space-y-4 text-xs"
            >
              <div className="font-extrabold text-sm text-slate-900 dark:text-white">SSHD Security Policy</div>

              {!passwordAuth && keys.length === 0 && (
                <div className="p-3 rounded-lg bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-800 text-amber-800 dark:text-amber-300 flex items-center gap-2">
                  <AlertTriangle className="w-4 h-4 shrink-0" />
                  <span>Add at least one SSH key in &quot;Authorized Keys&quot; before disabling password login.</span>
                </div>
              )}

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">SSH Port</label>
                  <input
                    type="number"
                    min={22}
                    max={65535}
                    value={port}
                    onChange={(e) => setPort(Number(e.target.value))}
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                  />
                </div>
                <div>
                  <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">Max Auth Tries</label>
                  <input
                    type="number"
                    min={2}
                    max={10}
                    value={maxAuthTries}
                    onChange={(e) => setMaxAuthTries(Number(e.target.value))}
                    className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                  />
                </div>
              </div>

              <div>
                <label className="block font-bold text-slate-700 dark:text-slate-300 mb-1">PermitRootLogin</label>
                <select
                  value={permitRoot}
                  onChange={(e) => setPermitRoot(e.target.value as 'yes' | 'prohibit-password' | 'no')}
                  className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-semibold"
                >
                  <option value="yes">yes (Allow root password &amp; key)</option>
                  <option value="prohibit-password">prohibit-password (Root SSH Key Only — Recommended)</option>
                  <option value="no">no (Disable root SSH completely)</option>
                </select>
              </div>

              <div className="space-y-2 pt-1">
                <label className="flex items-center justify-between p-3 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 cursor-pointer">
                  <div>
                    <div className="font-bold text-slate-800 dark:text-slate-200">Password Authentication</div>
                    <div className="text-[11px] text-slate-500">Disable once your SSH key is verified</div>
                  </div>
                  <input
                    type="checkbox"
                    checked={passwordAuth}
                    onChange={(e) => setPasswordAuth(e.target.checked)}
                    className="w-4 h-4 accent-emerald-600"
                  />
                </label>

                <label className="flex items-center justify-between p-3 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 cursor-pointer">
                  <div>
                    <div className="font-bold text-slate-800 dark:text-slate-200">Public Key Authentication</div>
                    <div className="text-[11px] text-slate-500">Allow SSH key logins from authorized_keys</div>
                  </div>
                  <input
                    type="checkbox"
                    checked={pubkeyAuth}
                    onChange={(e) => setPubkeyAuth(e.target.checked)}
                    className="w-4 h-4 accent-emerald-600"
                  />
                </label>
              </div>

              <button
                type="submit"
                disabled={saving}
                className="w-full py-2.5 rounded-xl bg-[#16A34A] hover:bg-[#15803D] text-white font-bold flex items-center justify-center gap-2 cursor-pointer disabled:opacity-50"
              >
                <Save className="w-4 h-4" />
                {saving ? 'Validating & Applying...' : 'Validate (sshd -t) & Apply SSH Policy'}
              </button>
            </form>

            {/* Recent SSH Logins */}
            <div className="lg:col-span-6 p-5 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 space-y-3">
              <div className="flex items-center gap-2 font-extrabold text-sm text-slate-900 dark:text-white">
                <History className="w-4 h-4 text-emerald-600" />
                Recent SSH Login History
              </div>
              <div className="overflow-x-auto">
                <table className="w-full text-xs text-left">
                  <thead className="bg-slate-50 dark:bg-slate-900 text-slate-500 border-b border-slate-200 dark:border-slate-800">
                    <tr>
                      <th className="px-3 py-2 font-bold">User</th>
                      <th className="px-3 py-2 font-bold">Source IP</th>
                      <th className="px-3 py-2 font-bold">Session / Time</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                    {recentLogins.map((l, i) => (
                      <tr key={i}>
                        <td className="px-3 py-2 font-mono font-bold text-slate-800 dark:text-slate-200">{l.user}</td>
                        <td className="px-3 py-2 font-mono text-emerald-700 dark:text-emerald-400">{l.ip}</td>
                        <td className="px-3 py-2 text-slate-500">{l.detail}</td>
                      </tr>
                    ))}
                    {recentLogins.length === 0 && (
                      <tr>
                        <td colSpan={3} className="px-3 py-6 text-center text-slate-400">
                          No recent SSH logins reported.
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        )}

        {/* TAB 2: Authorized Keys */}
        {activeTab === 'keys' && (
          <div className="space-y-4">
            <form
              onSubmit={handleAddKey}
              className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 space-y-3"
            >
              <div className="text-xs font-bold text-slate-800 dark:text-slate-100">Add SSH Public Key (/root/.ssh/authorized_keys)</div>
              <textarea
                rows={3}
                value={newKey}
                onChange={(e) => setNewKey(e.target.value)}
                placeholder="ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI... user@macbook"
                className="w-full p-3 text-xs font-mono rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-100"
              />
              <button
                type="submit"
                disabled={saving || !newKey.trim()}
                className="px-4 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white text-xs font-bold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                <Plus className="w-4 h-4" />
                Install Public Key
              </button>
            </form>

            <div className="rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 overflow-hidden">
              <table className="w-full text-xs text-left">
                <thead className="bg-slate-50 dark:bg-slate-900 text-slate-500 border-b border-slate-200 dark:border-slate-800">
                  <tr>
                    <th className="px-4 py-2.5 font-bold">Type</th>
                    <th className="px-4 py-2.5 font-bold">Key Fingerprint Preview</th>
                    <th className="px-4 py-2.5 font-bold">Comment</th>
                    <th className="px-4 py-2.5 font-bold text-right">Action</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {keys.map((k) => (
                    <tr key={k.index}>
                      <td className="px-4 py-2.5 font-mono font-bold text-emerald-700 dark:text-emerald-400">{k.type}</td>
                      <td className="px-4 py-2.5 font-mono text-slate-600 dark:text-slate-300">{k.preview}</td>
                      <td className="px-4 py-2.5 text-slate-500">{k.comment || '-'}</td>
                      <td className="px-4 py-2.5 text-right">
                        <button
                          onClick={() => handleDeleteKey(k.index)}
                          className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-rose-50 dark:bg-rose-950/50 text-rose-600 hover:bg-rose-600 hover:text-white text-[11px] font-bold cursor-pointer"
                        >
                          <Trash2 className="w-3 h-3" />
                          Remove
                        </button>
                      </td>
                    </tr>
                  ))}
                  {keys.length === 0 && (
                    <tr>
                      <td colSpan={4} className="px-4 py-8 text-center text-slate-400">
                        No SSH public keys installed yet.
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>
        )}

        {/* TAB 3: Website Tamper-Proof */}
        {activeTab === 'tamper' && (
          <div className="space-y-4">
            <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 flex flex-wrap items-center gap-2">
              <input
                type="text"
                value={customPath}
                onChange={(e) => setCustomPath(e.target.value)}
                placeholder="Custom file path inside /var/www (e.g. /var/www/site.com/public_html/wp-config.php)"
                className="flex-1 min-w-[260px] px-3 py-2 text-xs font-mono rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700"
              />
              <button
                onClick={() => handleToggleTamper(customPath, true)}
                disabled={!customPath.trim() || busyPath === customPath}
                className="px-3.5 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white text-xs font-bold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                <Lock className="w-3.5 h-3.5" />
                Lock (+i)
              </button>
              <button
                onClick={() => handleToggleTamper(customPath, false)}
                disabled={!customPath.trim() || busyPath === customPath}
                className="px-3.5 py-2 rounded-lg bg-amber-500 hover:bg-amber-600 text-white text-xs font-bold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                <Unlock className="w-3.5 h-3.5" />
                Unlock (-i)
              </button>
            </div>

            <div className="rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 overflow-hidden">
              <table className="w-full text-xs text-left">
                <thead className="bg-slate-50 dark:bg-slate-900 text-slate-500 border-b border-slate-200 dark:border-slate-800">
                  <tr>
                    <th className="px-4 py-2.5 font-bold">Website</th>
                    <th className="px-4 py-2.5 font-bold">Protected Entry / Config File</th>
                    <th className="px-4 py-2.5 font-bold">Status</th>
                    <th className="px-4 py-2.5 font-bold text-right">Tamper-Proof Action</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {tamperTargets.map((t) => (
                    <tr key={t.path}>
                      <td className="px-4 py-2.5 font-bold text-slate-900 dark:text-white">{t.site}</td>
                      <td className="px-4 py-2.5 font-mono text-[11px] text-slate-600 dark:text-slate-300">{t.path}</td>
                      <td className="px-4 py-2.5">
                        {t.immutable ? (
                          <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-emerald-100 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 text-[10px] font-bold">
                            <Lock className="w-3 h-3" /> IMMUTABLE (+i)
                          </span>
                        ) : (
                          <span className="px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-500 text-[10px] font-semibold">
                            Writable
                          </span>
                        )}
                      </td>
                      <td className="px-4 py-2.5 text-right">
                        <button
                          onClick={() => handleToggleTamper(t.path, !t.immutable)}
                          disabled={busyPath === t.path}
                          className={`inline-flex items-center gap-1 px-3 py-1 rounded-lg text-[11px] font-bold cursor-pointer ${
                            t.immutable
                              ? 'bg-amber-50 dark:bg-amber-950/50 text-amber-700 dark:text-amber-300 hover:bg-amber-500 hover:text-white'
                              : 'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-300 hover:bg-emerald-600 hover:text-white'
                          }`}
                        >
                          {t.immutable ? <Unlock className="w-3 h-3" /> : <Lock className="w-3 h-3" />}
                          {t.immutable ? 'Unlock' : 'Lock File'}
                        </button>
                      </td>
                    </tr>
                  ))}
                  {tamperTargets.length === 0 && (
                    <tr>
                      <td colSpan={4} className="px-4 py-8 text-center text-slate-400">
                        No website core entry files detected under /var/www.
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>
        )}
      </div>
    </DashboardShell>
  );
}
