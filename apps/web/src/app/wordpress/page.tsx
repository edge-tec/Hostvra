'use client';

import React, { useState, useEffect, useCallback } from 'react';
import {
  Globe,
  ShieldCheck,
  KeyRound,
  Copy,
  RefreshCw,
  CheckCircle2,
  AlertTriangle,
  ExternalLink,
  Sparkles,
  X,
} from 'lucide-react';
import { DashboardShell } from '@/components/DashboardShell';
import { apiFetch } from '@/lib/api';

interface WPSiteOverview {
  domain: string;
  path: string;
  wp_version: string;
  security_score: number;
  file_edit_disabled: boolean;
  debug_disabled: boolean;
  xmlrpc_blocked: boolean;
  config_perm_hardened: boolean;
  readme_removed: boolean;
  plugin_count: number;
}

export default function WPToolkitPage() {
  const [sites, setSites] = useState<WPSiteOverview[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyPath, setBusyPath] = useState<string | null>(null);
  const [toast, setToast] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  // Clone Modal
  const [cloneSource, setCloneSource] = useState<WPSiteOverview | null>(null);
  const [stagingDomain, setStagingDomain] = useState('');
  const [cloning, setCloning] = useState(false);

  const fetchSites = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiFetch<{ sites: WPSiteOverview[] }>('/api/v1/wp-toolkit/sites');
      if (res.success && res.data) {
        setSites(res.data.sites || []);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchSites();
  }, [fetchSites]);

  const handleHarden = async (site: WPSiteOverview) => {
    setBusyPath(site.path);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/wp-toolkit/harden', {
        method: 'POST',
        body: JSON.stringify({ path: site.path }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || `${site.domain} hardened` });
        fetchSites();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Hardening failed' });
      }
    } finally {
      setBusyPath(null);
    }
  };

  const handleMagicLogin = async (site: WPSiteOverview) => {
    setBusyPath(site.path);
    try {
      const res = await apiFetch<{ login_url?: string }>('/api/v1/wp-toolkit/sso', {
        method: 'POST',
        body: JSON.stringify({ domain: site.domain, path: site.path }),
      });
      if (res.success && res.data?.login_url) {
        setToast({ type: 'success', text: `Opening 1-click WP-Admin SSO for ${site.domain} (expires in 60s)...` });
        window.open(res.data.login_url, '_blank', 'noopener,noreferrer');
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Failed to generate magic login link' });
      }
    } finally {
      setBusyPath(null);
    }
  };

  const handleClone = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!cloneSource || !stagingDomain.trim()) return;
    setCloning(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/wp-toolkit/clone', {
        method: 'POST',
        body: JSON.stringify({
          source_path: cloneSource.path,
          staging_domain: stagingDomain.trim(),
        }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || 'Staging clone completed' });
        setCloneSource(null);
        setStagingDomain('');
        fetchSites();
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Clone failed' });
      }
    } finally {
      setCloning(false);
    }
  };

  const avgScore = sites.length
    ? Math.round(sites.reduce((acc, s) => acc + s.security_score, 0) / sites.length)
    : 100;

  return (
    <DashboardShell>
      <div className="space-y-4">
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-sky-100 dark:bg-sky-950/60 flex items-center justify-center text-sky-600 dark:text-sky-400">
              <Sparkles className="w-5 h-5" />
            </div>
            <div>
              <h1 className="text-base sm:text-lg font-extrabold text-slate-900 dark:text-white flex items-center gap-2">
                WordPress Toolkit Pro
                <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-sky-100 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800">
                  SSO &amp; HARDENING
                </span>
              </h1>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Auto-discover all WordPress sites, 1-click WP-Admin Magic Login, security hardening, and staging clone
              </p>
            </div>
          </div>

          <button
            onClick={fetchSites}
            className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700 flex items-center gap-1.5 cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            Scan /var/www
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

        {/* Summary Cards */}
        <div className="grid grid-cols-2 lg:grid-cols-3 gap-3">
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Discovered WordPress Sites</div>
            <div className="mt-1 text-2xl font-extrabold font-mono text-slate-900 dark:text-white">{sites.length}</div>
          </div>
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800">
            <div className="text-xs text-slate-500 font-semibold">Average Security Score</div>
            <div className={`mt-1 text-2xl font-extrabold font-mono ${avgScore >= 80 ? 'text-emerald-600' : 'text-amber-500'}`}>
              {avgScore}%
            </div>
          </div>
          <div className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 col-span-2 lg:col-span-1">
            <div className="text-xs text-slate-500 font-semibold">Hardening Checks</div>
            <div className="mt-1.5 text-xs text-slate-600 dark:text-slate-300">
              XML-RPC Block · File Edit Lock · 0600 wp-config · Debug Off
            </div>
          </div>
        </div>

        {/* Sites Grid */}
        {sites.length === 0 ? (
          <div className="p-10 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 text-center space-y-2">
            <Globe className="w-8 h-8 text-slate-400 mx-auto" />
            <div className="text-sm font-bold text-slate-800 dark:text-slate-100">No WordPress sites detected under /var/www</div>
            <p className="text-xs text-slate-500">
              Install WordPress from Websites or App Store and click &quot;Scan /var/www&quot; to manage it here.
            </p>
          </div>
        ) : (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            {sites.map((site) => (
              <div
                key={site.path}
                className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm space-y-3"
              >
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <a
                      href={`https://${site.domain}`}
                      target="_blank"
                      rel="noreferrer"
                      className="text-sm font-extrabold text-slate-900 dark:text-white hover:text-emerald-600 inline-flex items-center gap-1.5"
                    >
                      {site.domain}
                      <ExternalLink className="w-3.5 h-3.5 text-slate-400" />
                    </a>
                    <div className="text-[11px] font-mono text-slate-500 mt-0.5">
                      WP {site.wp_version} · {site.plugin_count} Plugins · {site.path}
                    </div>
                  </div>
                  <span
                    className={`px-2.5 py-1 rounded-full text-xs font-extrabold font-mono ${
                      site.security_score >= 90
                        ? 'bg-emerald-100 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300'
                        : site.security_score >= 60
                          ? 'bg-amber-100 dark:bg-amber-950/60 text-amber-700 dark:text-amber-300'
                          : 'bg-rose-100 dark:bg-rose-950/60 text-rose-700 dark:text-rose-300'
                    }`}
                  >
                    {site.security_score}/100
                  </span>
                </div>

                {/* Security Checklist Pills */}
                <div className="flex flex-wrap gap-1.5 text-[10px] font-bold">
                  {[
                    { label: 'File Edit Disabled', ok: site.file_edit_disabled },
                    { label: 'XML-RPC Blocked', ok: site.xmlrpc_blocked },
                    { label: 'wp-config 0600', ok: site.config_perm_hardened },
                    { label: 'Debug Off', ok: site.debug_disabled },
                    { label: 'Readme Removed', ok: site.readme_removed },
                  ].map((item) => (
                    <span
                      key={item.label}
                      className={`inline-flex items-center gap-1 px-2 py-0.5 rounded border ${
                        item.ok
                          ? 'bg-emerald-50 dark:bg-emerald-950/40 border-emerald-200 dark:border-emerald-800 text-emerald-700 dark:text-emerald-300'
                          : 'bg-amber-50 dark:bg-amber-950/40 border-amber-200 dark:border-amber-800 text-amber-700 dark:text-amber-300'
                      }`}
                    >
                      {item.ok ? <CheckCircle2 className="w-3 h-3" /> : <AlertTriangle className="w-3 h-3" />}
                      {item.label}
                    </span>
                  ))}
                </div>

                {/* Action Buttons */}
                <div className="flex flex-wrap items-center gap-2 pt-1 border-t border-slate-100 dark:border-slate-800">
                  <button
                    onClick={() => handleMagicLogin(site)}
                    disabled={busyPath === site.path}
                    className="px-3 py-1.5 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white text-xs font-bold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
                  >
                    <KeyRound className="w-3.5 h-3.5" />
                    1-Click WP-Admin SSO
                  </button>
                  <button
                    onClick={() => handleHarden(site)}
                    disabled={busyPath === site.path || site.security_score === 100}
                    className="px-3 py-1.5 rounded-lg bg-sky-50 dark:bg-sky-950/50 hover:bg-sky-600 text-sky-700 dark:text-sky-300 hover:text-white border border-sky-200 dark:border-sky-800 text-xs font-bold flex items-center gap-1.5 cursor-pointer disabled:opacity-40"
                  >
                    <ShieldCheck className="w-3.5 h-3.5" />
                    {site.security_score === 100 ? 'Hardened' : 'Harden Security'}
                  </button>
                  <button
                    onClick={() => {
                      setCloneSource(site);
                      setStagingDomain(`staging.${site.domain}`);
                    }}
                    className="px-3 py-1.5 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 text-xs font-bold flex items-center gap-1.5 cursor-pointer"
                  >
                    <Copy className="w-3.5 h-3.5" />
                    Clone to Staging
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Clone to Staging Modal */}
      {cloneSource && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="w-full max-w-md rounded-2xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-2xl p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">Clone WordPress to Staging</h3>
              <button onClick={() => setCloneSource(null)} className="text-slate-400 hover:text-slate-600 cursor-pointer">
                <X className="w-4 h-4" />
              </button>
            </div>
            <form onSubmit={handleClone} className="space-y-3 text-xs">
              <div>
                <div className="font-semibold text-slate-500">Source Site</div>
                <div className="font-mono font-bold text-slate-800 dark:text-slate-200 mt-0.5">{cloneSource.path}</div>
              </div>
              <div>
                <label className="block font-bold mb-1">Staging Domain</label>
                <input
                  required
                  value={stagingDomain}
                  onChange={(e) => setStagingDomain(e.target.value)}
                  placeholder="staging.example.com"
                  className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                />
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button type="button" onClick={() => setCloneSource(null)} className="px-4 py-2 rounded-lg bg-slate-100 dark:bg-slate-800 font-semibold cursor-pointer">
                  Cancel
                </button>
                <button type="submit" disabled={cloning} className="px-4 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white font-bold cursor-pointer disabled:opacity-50">
                  {cloning ? 'Cloning...' : 'Start Clone'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </DashboardShell>
  );
}
