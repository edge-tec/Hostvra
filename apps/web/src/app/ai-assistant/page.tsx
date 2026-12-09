'use client';

import React, { useState, useEffect, useCallback } from 'react';
import {
  Sparkles,
  Container,
  RefreshCw,
  CheckCircle2,
  AlertTriangle,
  ShieldAlert,
  Rocket,
  Copy,
  Search,
  X,
} from 'lucide-react';
import { DashboardShell } from '@/components/DashboardShell';
import { apiFetch } from '@/lib/api';

interface DiagnosticFinding {
  id: string;
  severity: 'critical' | 'warning' | 'ok';
  category: string;
  title: string;
  detail: string;
  remediation?: string;
}

interface DockerAppTemplate {
  id: string;
  name: string;
  category: string;
  description: string;
  image: string;
  default_port: number;
  container_port: number;
}

export default function AIAssistantPage() {
  const [activeTab, setActiveTab] = useState<'doctor' | 'templates'>('doctor');
  const [loading, setLoading] = useState(true);
  const [healthScore, setHealthScore] = useState(100);
  const [findings, setFindings] = useState<DiagnosticFinding[]>([]);
  const [templates, setTemplates] = useState<DockerAppTemplate[]>([]);
  const [dockerInstalled, setDockerInstalled] = useState(false);

  // Log Analyzer
  const [logInput, setLogInput] = useState('');
  const [analyzing, setAnalyzing] = useState(false);
  const [logMatches, setLogMatches] = useState<DiagnosticFinding[]>([]);

  // Deploy Modal
  const [deployTarget, setDeployTarget] = useState<DockerAppTemplate | null>(null);
  const [stackName, setStackName] = useState('');
  const [hostPort, setHostPort] = useState(5678);
  const [deploying, setDeploying] = useState(false);

  const [toast, setToast] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  const fetchAll = useCallback(async () => {
    setLoading(true);
    try {
      const [diagRes, tplRes] = await Promise.all([
        apiFetch<{ health_score: number; findings: DiagnosticFinding[] }>('/api/v1/ai-assistant/diagnose'),
        apiFetch<{ docker_installed: boolean; templates: DockerAppTemplate[] }>('/api/v1/docker/templates'),
      ]);
      if (diagRes.success && diagRes.data) {
        setHealthScore(diagRes.data.health_score ?? 100);
        setFindings(diagRes.data.findings || []);
      }
      if (tplRes.success && tplRes.data) {
        setDockerInstalled(Boolean(tplRes.data.docker_installed));
        setTemplates(tplRes.data.templates || []);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchAll();
  }, [fetchAll]);

  const handleAnalyzeLog = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!logInput.trim()) return;
    setAnalyzing(true);
    try {
      const res = await apiFetch<{ matches: DiagnosticFinding[] }>('/api/v1/ai-assistant/analyze-log', {
        method: 'POST',
        body: JSON.stringify({ log_text: logInput }),
      });
      if (res.success && res.data) {
        setLogMatches(res.data.matches || []);
      }
    } finally {
      setAnalyzing(false);
    }
  };

  const handleDeployTemplate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!deployTarget) return;
    setDeploying(true);
    try {
      const res = await apiFetch<{ message?: string }>('/api/v1/docker/templates/deploy', {
        method: 'POST',
        body: JSON.stringify({
          template_id: deployTarget.id,
          stack_name: stackName.trim(),
          host_port: hostPort,
        }),
      });
      if (res.success) {
        setToast({ type: 'success', text: res.data?.message || `${deployTarget.name} deployed!` });
        setDeployTarget(null);
      } else {
        setToast({ type: 'error', text: res.error?.message || 'Docker deploy failed' });
      }
    } finally {
      setDeploying(false);
    }
  };

  const copyCommand = (cmd: string) => {
    navigator.clipboard?.writeText(cmd);
    setToast({ type: 'success', text: 'Remediation command copied to clipboard!' });
  };

  const renderFindingCard = (f: DiagnosticFinding) => {
    const borderClass =
      f.severity === 'critical'
        ? 'border-rose-200 dark:border-rose-900/70 bg-rose-50/40 dark:bg-rose-950/20'
        : f.severity === 'warning'
          ? 'border-amber-200 dark:border-amber-900/70 bg-amber-50/40 dark:bg-amber-950/20'
          : 'border-emerald-200 dark:border-emerald-900/50 bg-emerald-50/30 dark:bg-emerald-950/10';

    return (
      <div key={f.id} className={`p-4 rounded-xl border space-y-2 ${borderClass}`}>
        <div className="flex items-start justify-between gap-2">
          <div className="flex items-center gap-2">
            {f.severity === 'critical' ? (
              <ShieldAlert className="w-4 h-4 text-rose-600 shrink-0" />
            ) : f.severity === 'warning' ? (
              <AlertTriangle className="w-4 h-4 text-amber-500 shrink-0" />
            ) : (
              <CheckCircle2 className="w-4 h-4 text-emerald-600 shrink-0" />
            )}
            <span className="text-xs font-extrabold text-slate-900 dark:text-white">{f.title}</span>
          </div>
          <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-white/80 dark:bg-slate-900 text-slate-600 dark:text-slate-300">
            {f.category}
          </span>
        </div>
        <p className="text-xs text-slate-600 dark:text-slate-300">{f.detail}</p>
        {f.remediation && (
          <div className="flex items-center justify-between gap-2 p-2.5 rounded-lg bg-[#0b101b] text-emerald-300 font-mono text-[11px]">
            <span className="break-all">{f.remediation}</span>
            <button
              onClick={() => copyCommand(f.remediation!)}
              title="Copy Fix Command"
              className="p-1.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 shrink-0 cursor-pointer"
            >
              <Copy className="w-3.5 h-3.5" />
            </button>
          </div>
        )}
      </div>
    );
  };

  return (
    <DashboardShell>
      <div className="space-y-4">
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-purple-100 dark:bg-purple-950/60 flex items-center justify-center text-purple-600 dark:text-purple-400">
              <Sparkles className="w-5 h-5" />
            </div>
            <div>
              <h1 className="text-base sm:text-lg font-extrabold text-slate-900 dark:text-white flex items-center gap-2">
                AI Server Doctor &amp; 1-Click Docker App Stacks
                <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-purple-100 dark:bg-purple-950/60 text-purple-700 dark:text-purple-300 border border-purple-200 dark:border-purple-800">
                  PRO SUITE
                </span>
              </h1>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Instant full-stack server diagnosis, log error root-cause analyzer, and 1-click Docker Compose app templates
              </p>
            </div>
          </div>

          <button
            onClick={fetchAll}
            className="px-3.5 py-1.5 rounded-lg text-xs font-bold bg-[#16A34A] hover:bg-[#15803D] text-white flex items-center gap-1.5 cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            Run Full Scan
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
        <div className="flex items-center gap-2 border-b border-slate-200 dark:border-slate-800 pb-2">
          <button
            onClick={() => setActiveTab('doctor')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 cursor-pointer ${
              activeTab === 'doctor' ? 'bg-[#16A34A] text-white' : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <Sparkles className="w-3.5 h-3.5" />
            AI Server Doctor (Score: {healthScore}/100)
          </button>
          <button
            onClick={() => setActiveTab('templates')}
            className={`px-4 py-2 rounded-lg text-xs font-bold flex items-center gap-2 cursor-pointer ${
              activeTab === 'templates' ? 'bg-[#16A34A] text-white' : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <Container className="w-3.5 h-3.5" />
            Docker 1-Click App Templates ({templates.length})
          </button>
        </div>

        {/* TAB 1: AI Server Doctor */}
        {activeTab === 'doctor' && (
          <div className="space-y-4">
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
              {findings.map(renderFindingCard)}
            </div>

            {/* Interactive Log Analyzer */}
            <form
              onSubmit={handleAnalyzeLog}
              className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 space-y-3"
            >
              <div className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
                <Search className="w-4 h-4 text-emerald-600" />
                Instant Error &amp; Log Root-Cause Analyzer
              </div>
              <textarea
                rows={4}
                value={logInput}
                onChange={(e) => setLogInput(e.target.value)}
                placeholder="Paste any Nginx 502 error, MariaDB slow query, Postfix/Gmail 421 error, Dovecot Permission denied, or OOM log here..."
                className="w-full p-3 text-xs font-mono rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-100"
              />
              <button
                type="submit"
                disabled={analyzing || !logInput.trim()}
                className="px-4 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white text-xs font-bold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                <Sparkles className="w-3.5 h-3.5" />
                {analyzing ? 'Diagnosing...' : 'Diagnose Root Cause & Get Fix'}
              </button>

              {logMatches.length > 0 && (
                <div className="space-y-2 pt-2">{logMatches.map(renderFindingCard)}</div>
              )}
            </form>
          </div>
        )}

        {/* TAB 2: Docker 1-Click Templates */}
        {activeTab === 'templates' && (
          <div className="space-y-4">
            {!dockerInstalled && (
              <div className="p-3 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-800 text-amber-800 dark:text-amber-300 text-xs flex items-center gap-2">
                <AlertTriangle className="w-4 h-4 shrink-0" />
                <span>Docker engine is not detected on this host. Install Docker from the App Store to deploy 1-click containers.</span>
              </div>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
              {templates.map((tpl) => (
                <div
                  key={tpl.id}
                  className="p-4 rounded-xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-sm flex flex-col justify-between space-y-3"
                >
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300">
                        {tpl.category}
                      </span>
                      <span className="text-[10px] font-mono text-slate-400">:{tpl.default_port}</span>
                    </div>
                    <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">{tpl.name}</h3>
                    <p className="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">{tpl.description}</p>
                    <div className="text-[10px] font-mono text-slate-400 truncate">{tpl.image}</div>
                  </div>
                  <button
                    onClick={() => {
                      setDeployTarget(tpl);
                      setStackName(tpl.id);
                      setHostPort(tpl.default_port);
                    }}
                    className="w-full py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white text-xs font-bold flex items-center justify-center gap-1.5 cursor-pointer"
                  >
                    <Rocket className="w-3.5 h-3.5" />
                    1-Click Deploy
                  </button>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>

      {/* Deploy Docker Template Modal */}
      {deployTarget && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="w-full max-w-md rounded-2xl bg-white dark:bg-[#121824] border border-slate-200 dark:border-slate-800 shadow-2xl p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">Deploy {deployTarget.name}</h3>
              <button onClick={() => setDeployTarget(null)} className="text-slate-400 hover:text-slate-600 cursor-pointer">
                <X className="w-4 h-4" />
              </button>
            </div>
            <form onSubmit={handleDeployTemplate} className="space-y-3 text-xs">
              <div>
                <label className="block font-bold mb-1">Stack Name</label>
                <input
                  required
                  value={stackName}
                  onChange={(e) => setStackName(e.target.value)}
                  className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                />
              </div>
              <div>
                <label className="block font-bold mb-1">Host Port</label>
                <input
                  type="number"
                  min={1024}
                  max={65535}
                  required
                  value={hostPort}
                  onChange={(e) => setHostPort(Number(e.target.value))}
                  className="w-full px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 font-mono"
                />
              </div>
              <div className="text-[11px] text-slate-500">
                Compose file will be created in <code className="font-mono">/opt/hostvra-stacks/{stackName || deployTarget.id}/docker-compose.yml</code>
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button type="button" onClick={() => setDeployTarget(null)} className="px-4 py-2 rounded-lg bg-slate-100 dark:bg-slate-800 font-semibold cursor-pointer">
                  Cancel
                </button>
                <button type="submit" disabled={deploying} className="px-4 py-2 rounded-lg bg-[#16A34A] hover:bg-[#15803D] text-white font-bold cursor-pointer disabled:opacity-50">
                  {deploying ? 'Deploying...' : 'Deploy Container'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </DashboardShell>
  );
}
