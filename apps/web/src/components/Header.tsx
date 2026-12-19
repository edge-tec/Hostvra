'use client';

import React, { useState, useEffect } from 'react';
import { useRouter } from 'next/navigation';
import {
  Bell,
  Sun,
  Moon,
  Shield,
  FileText,
  Languages,
  RotateCw,
  Wrench,
  Power,
  ChevronDown,
  User as UserIcon,
  Search,
  CheckCircle2,
  X,
  AlertTriangle,
  Server,
  Menu,
  Sparkles,
} from 'lucide-react';
import { clearStoredAuth, apiFetch, User, Organization } from '@/lib/api';
import { useTheme } from '@/components/ThemeProvider';
import { GlobalSearchModal } from '@/components/GlobalSearchModal';

export function Header() {
  const router = useRouter();
  const { theme, toggleTheme } = useTheme();
  const [user, setUser] = useState<User | null>(null);
  const [org, setOrg] = useState<Organization | null>(null);

  // Global Search Modal
  const [searchModalOpen, setSearchModalOpen] = useState(false);

  // Modals for Header Actions
  const [restartModalOpen, setRestartModalOpen] = useState(false);
  const [restartTarget, setRestartTarget] = useState<'panel' | 'nginx' | 'server'>('panel');
  const [restarting, setRestarting] = useState(false);

  const [fixModalOpen, setFixModalOpen] = useState(false);
  const [fixing, setFixing] = useState(false);
  const [fixLogs, setFixLogs] = useState<string[]>([]);

  const [updateModalOpen, setUpdateModalOpen] = useState(false);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updateStatus, setUpdateStatus] = useState('Check GitHub for available releases.');
  const [version, setVersion] = useState<{api_version?: string; channel?: string}>();
  const [osName, setOsName] = useState<string>('Ubuntu 24');
  const [hasAlerts, setHasAlerts] = useState<boolean>(false);
  const [userMenuOpen, setUserMenuOpen] = useState(false);
  const [mobileToolsOpen, setMobileToolsOpen] = useState(false);
  const [authChecked, setAuthChecked] = useState(false);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setSearchModalOpen((prev) => !prev);
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, []);

  useEffect(() => {
    async function loadMe() {
      try {
        const [meRes, telRes, alertsRes] = await Promise.all([
          apiFetch<{ user: User; org: Organization }>('/api/v1/auth/me'),
          apiFetch<{ telemetry: { os_name: string } }>('/api/v1/system/telemetry'),
          apiFetch<any[]>('/api/v1/alerts'),
        ]);
        if (meRes.success && meRes.data) {
          setUser(meRes.data.user);
          setOrg(meRes.data.org);
        } else if (!meRes.success) {
          clearStoredAuth();
          router.replace('/login');
          return;
        }
        if (telRes.success && telRes.data?.telemetry?.os_name) {
          const raw = telRes.data.telemetry.os_name;
          const short = raw.includes('Ubuntu') ? 'Ubuntu 24.04' : raw.slice(0, 14);
          setOsName(short);
        }
        if (alertsRes.success && alertsRes.data && alertsRes.data.length > 0) {
          setHasAlerts(true);
        }
      } catch (e) {
        clearStoredAuth();
        router.replace('/login');
      } finally {
        setAuthChecked(true);
      }
    }
    loadMe();
  }, [router]);

  const triggerMobileSidebar = () => {
    window.dispatchEvent(new CustomEvent('hostvra_toggle_mobile_sidebar'));
  };

  const executeRestart = async () => {
    setRestarting(true);
    try {
      await apiFetch('/api/v1/system/restart', {
        method: 'POST',
        body: JSON.stringify({ target: restartTarget }),
      });
    } catch (e) {
      // Ignore network drop on service restart
    }
    setTimeout(() => {
      setRestarting(false);
      setRestartModalOpen(false);
      if (restartTarget === 'panel' || restartTarget === 'server') {
        window.location.reload();
      }
    }, 2500);
  };

  const executeFix = async () => {
    setFixing(true);
    setFixLogs(['Starting checks…']);
    try {
      const res = await apiFetch<{ success: boolean; logs: string[]; health: string }>('/api/v1/system/fix', {
        method: 'POST',
      });
      if (res.success && res.data?.logs) {
        setFixLogs(res.data.logs);
      } else {
        setFixLogs([res.error?.message || 'Diagnostics unavailable. Please retry.']);
      }
    } catch {
      setFixLogs(['Could not reach the diagnostics service.']);
    } finally {
      setFixing(false);
    }
  };

  const executeCheckUpdate = async () => {
    setCheckingUpdate(true);
    try {
      const res = await apiFetch<{
        system: { api_version: string; channel: string; update_available: boolean };
        latest_release?: { version: string };
      }>('/api/v1/system/updates/check', { method: 'POST' });
      const latest = res.data?.latest_release?.version;
      setVersion(res.data?.system);
      if (!res.data?.system || !latest || latest === 'unknown-offline') {
        setUpdateStatus(res.error?.message || 'Cannot verify the latest release. Retry later.');
      } else if (latest.startsWith('main-')) {
        setUpdateStatus(`Latest GitHub commit · ${latest.slice(5)} · No release comparison available`);
      } else {
        setUpdateStatus(`GitHub release · ${latest} · ${res.data.system.update_available ? 'Update available' : 'No update reported'}`);
      }
    } catch {
      setUpdateStatus('Update check failed. Retry later.');
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleLogout = () => {
    clearStoredAuth();
    router.push('/login');
  };

  return (
    <>
      <header className="h-16 w-full flex-shrink-0 border-b border-slate-200 dark:border-slate-800 bg-white dark:bg-[#0B1120] px-4 sm:px-6 flex items-center justify-between z-20 shadow-xs">
        {/* Left: Mobile Toggle & Global Search Bar */}
        <div className="flex items-center gap-3 sm:gap-4 flex-1 max-w-xl">
          {/* Mobile Hamburger Button */}
          <button
            onClick={triggerMobileSidebar}
            className="p-2 rounded-lg text-slate-500 hover:text-slate-800 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 lg:hidden flex items-center justify-center flex-shrink-0 cursor-pointer"
            title="Open Menu"
            aria-label="Open mobile menu"
          >
            <Menu className="w-5 h-5" />
          </button>

          {/* Clean Enterprise Interactive Search Bar */}
          <button
            type="button"
            onClick={() => setSearchModalOpen(true)}
            className="relative w-full max-w-md hidden sm:flex items-center text-left pl-9 pr-14 py-2 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/80 dark:bg-slate-900/60 border border-slate-200/90 dark:border-slate-800 rounded-xl hover:border-emerald-500/50 hover:bg-white dark:hover:bg-slate-900/90 focus:outline-none focus:ring-2 focus:ring-emerald-500/20 transition-all duration-200 cursor-pointer group shadow-2xs"
          >
            <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none">
              <Search className="h-4 w-4 text-slate-400 group-hover:text-emerald-500 transition-colors" />
            </div>
            <span className="truncate font-medium">Search anything... (domains, files, settings)</span>
            <div className="absolute inset-y-0 right-0 pr-2.5 flex items-center pointer-events-none">
              <kbd className="hidden md:inline-flex items-center gap-0.5 px-2 py-0.5 text-[10px] font-mono font-medium text-slate-500 dark:text-slate-400 bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700/80 rounded-md shadow-2xs group-hover:border-emerald-500/30 transition-colors">
                Ctrl + K
              </kbd>
            </div>
          </button>

          {/* Mobile Search Button */}
          <button
            onClick={() => setSearchModalOpen(true)}
            className="p-2 rounded-xl text-slate-500 hover:text-slate-800 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 sm:hidden flex items-center justify-center flex-shrink-0 cursor-pointer transition"
            title="Search Platform"
            aria-label="Search Platform"
          >
            <Search className="w-5 h-5" />
          </button>
        </div>

        {/* Right: Actions, Node Status & User Dropdown */}
        <div className="flex items-center gap-1.5 sm:gap-2.5 flex-shrink-0">
          {/* Server Node Status */}
          <div className="hidden lg:flex items-center gap-2 px-3 py-1.5 rounded-xl bg-slate-50 dark:bg-slate-900/80 border border-slate-200/80 dark:border-slate-800 text-xs text-slate-700 dark:text-slate-200 font-semibold shadow-2xs">
            <span className="relative flex h-2 w-2">
              <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
              <span className="relative inline-flex rounded-full h-2 w-2 bg-emerald-500" />
            </span>
            <span className="tracking-tight">{osName}</span>
          </div>

          {/* Quick System Tools (Green Update, Orange Fix, Rose Restart) - Desktop & Tablet */}
          <div className="hidden sm:flex items-center gap-1.5">
            <button
              onClick={() => setUpdateModalOpen(true)}
              title="System Updates"
              className="px-2.5 py-1.5 rounded-xl text-xs font-semibold text-emerald-700 dark:text-emerald-300 bg-emerald-50/90 dark:bg-emerald-950/40 hover:bg-emerald-100/90 dark:hover:bg-emerald-900/50 border border-emerald-200/90 dark:border-emerald-800/80 flex items-center gap-1.5 transition-all duration-200 shadow-2xs hover:shadow-xs hover:-translate-y-0.5 cursor-pointer"
            >
              <RotateCw className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400 group-hover:rotate-45 transition-transform" />
              <span className="hidden md:inline">Update</span>
            </button>

            <button
              onClick={() => {
                setFixModalOpen(true);
                executeFix();
              }}
              title="Panel Diagnostics"
              className="px-2.5 py-1.5 rounded-xl text-xs font-semibold text-orange-700 dark:text-orange-300 bg-orange-50/90 dark:bg-orange-950/40 hover:bg-orange-100/90 dark:hover:bg-orange-900/50 border border-orange-200/90 dark:border-orange-800/80 flex items-center gap-1.5 transition-all duration-200 shadow-2xs hover:shadow-xs hover:-translate-y-0.5 cursor-pointer"
            >
              <Wrench className="w-3.5 h-3.5 text-orange-600 dark:text-orange-400" />
              <span className="hidden md:inline">Checks</span>
            </button>

            <button
              onClick={() => setRestartModalOpen(true)}
              title="Restart Services"
              className="px-2.5 py-1.5 rounded-xl text-xs font-semibold text-rose-700 dark:text-rose-300 bg-rose-50/90 dark:bg-rose-950/40 hover:bg-rose-100/90 dark:hover:bg-rose-900/50 border border-rose-200/90 dark:border-rose-800/80 flex items-center gap-1.5 transition-all duration-200 shadow-2xs hover:shadow-xs hover:-translate-y-0.5 cursor-pointer"
            >
              <Power className="w-3.5 h-3.5 text-rose-600 dark:text-rose-400" />
              <span className="hidden md:inline">Restart</span>
            </button>
          </div>

          {/* Quick System Tools (Mobile Dropdown Toggle) */}
          <div className="relative sm:hidden">
            <button
              onClick={() => {
                setMobileToolsOpen(!mobileToolsOpen);
                setUserMenuOpen(false);
              }}
              className={`p-2 rounded-lg transition relative cursor-pointer ${
                mobileToolsOpen
                  ? 'bg-orange-100 dark:bg-orange-950/60 text-orange-700 dark:text-orange-300'
                  : 'text-slate-500 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
              title="Quick System Actions"
              aria-label="Quick System Actions"
            >
              <Wrench className="w-4 h-4 text-orange-600 dark:text-orange-400" />
            </button>

            {mobileToolsOpen && (
              <>
                <div
                  className="fixed inset-0 z-40 bg-black/20 sm:hidden"
                  onClick={() => setMobileToolsOpen(false)}
                />
                <div
                  className="fixed left-3 right-3 top-[68px] max-w-xs mx-auto sm:hidden bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 rounded-2xl shadow-2xl py-2 z-50 animate-fadeIn"
                >
                  <div className="px-3.5 pb-2 mb-1.5 border-b border-slate-100 dark:border-slate-800 flex items-center justify-between">
                    <span className="text-[11px] font-bold uppercase tracking-wider text-slate-400 dark:text-slate-500">System Actions</span>
                    <div className="flex items-center gap-1.5 px-2 py-0.5 rounded-full bg-slate-100 dark:bg-slate-800 text-[10px] font-semibold text-slate-700 dark:text-slate-300">
                      <span className="relative flex h-1.5 w-1.5">
                        <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
                        <span className="relative inline-flex rounded-full h-1.5 w-1.5 bg-emerald-500" />
                      </span>
                      <span>{osName}</span>
                    </div>
                  </div>

                  <div className="space-y-1 px-1.5">
                    <button
                      onClick={() => {
                        setMobileToolsOpen(false);
                        setUpdateModalOpen(true);
                      }}
                      className="w-full px-3 py-2 rounded-lg text-xs font-semibold text-emerald-700 dark:text-emerald-300 hover:bg-emerald-50 dark:hover:bg-emerald-950/40 flex items-center gap-2.5 transition text-left cursor-pointer"
                    >
                      <RotateCw className="w-4 h-4 text-emerald-600 dark:text-emerald-400 flex-shrink-0" />
                      <div>
                        <div>System Updates</div>
                        <div className="text-[10px] font-normal text-slate-500 dark:text-slate-400">Check and apply latest panel updates</div>
                      </div>
                    </button>

                    <button
                      onClick={() => {
                        setMobileToolsOpen(false);
                        setFixModalOpen(true);
                        executeFix();
                      }}
                      className="w-full px-3 py-2 rounded-lg text-xs font-semibold text-orange-700 dark:text-orange-300 hover:bg-orange-50 dark:hover:bg-orange-950/40 flex items-center gap-2.5 transition text-left cursor-pointer"
                    >
                      <Wrench className="w-4 h-4 text-orange-600 dark:text-orange-400 flex-shrink-0" />
                      <div>
                        <div>Panel Diagnostics</div>
                        <div className="text-[10px] font-normal text-slate-500 dark:text-slate-400">Check directories and web server syntax</div>
                      </div>
                    </button>

                    <button
                      onClick={() => {
                        setMobileToolsOpen(false);
                        setRestartModalOpen(true);
                      }}
                      className="w-full px-3 py-2 rounded-lg text-xs font-semibold text-rose-700 dark:text-rose-300 hover:bg-rose-50 dark:hover:bg-rose-950/40 flex items-center gap-2.5 transition text-left cursor-pointer"
                    >
                      <Power className="w-4 h-4 text-rose-600 dark:text-rose-400 flex-shrink-0" />
                      <div>
                        <div>Restart Services</div>
                        <div className="text-[10px] font-normal text-slate-500 dark:text-slate-400">Reload panel, Nginx, or server node</div>
                      </div>
                    </button>
                  </div>
                </div>
              </>
            )}
          </div>

          <div className="h-5 w-px bg-slate-200 dark:bg-slate-800 mx-0.5 hidden sm:block" />

          {/* Notifications Bell */}
          <button
            onClick={() => router.push('/alerts')}
            className="p-2 rounded-lg text-slate-500 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition relative cursor-pointer"
            title="Notifications & Incidents"
          >
            <Bell className="w-4 h-4" />
            <span className="w-2 h-2 rounded-full bg-orange-500 absolute top-1.5 right-1.5 ring-2 ring-white dark:ring-slate-900" />
          </button>

          {/* Light / Dark Mode Toggle */}
          <button
            onClick={toggleTheme}
            className="p-2 rounded-lg text-slate-500 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            title={theme === 'dark' ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
          >
            {theme === 'dark' ? (
              <Sun className="w-4 h-4 text-amber-400" />
            ) : (
              <Moon className="w-4 h-4 text-slate-600" />
            )}
          </button>

          {/* User Profile Dropdown or Sign In */}
          {user ? (
            <div className="relative">
              <button
                onClick={() => {
                  setUserMenuOpen(!userMenuOpen);
                  setMobileToolsOpen(false);
                }}
                className="flex items-center gap-2.5 pl-2 pr-1.5 py-1 rounded-lg hover:bg-slate-50 dark:hover:bg-slate-800 border border-transparent hover:border-slate-200 dark:hover:border-slate-700 transition cursor-pointer"
              >
                <div className="w-8 h-8 rounded-full bg-emerald-50 dark:bg-emerald-950/50 border border-emerald-200 dark:border-emerald-800 flex items-center justify-center text-emerald-700 dark:text-emerald-400 font-bold text-xs flex-shrink-0">
                  {(user.full_name?.[0] || 'U').toUpperCase()}
                </div>

                <div className="text-left hidden sm:block">
                  <div className="text-xs font-semibold text-slate-900 dark:text-white leading-tight truncate max-w-[120px]">
                    {user.full_name}
                  </div>
                  <div className="text-[10px] font-medium text-emerald-600 dark:text-emerald-400 flex items-center gap-1">
                    <span>{user.role || 'Admin'}</span>
                  </div>
                </div>

                <ChevronDown className="w-3.5 h-3.5 text-slate-400 flex-shrink-0" />
              </button>

              {/* Dropdown Menu */}
              {userMenuOpen && (
                <>
                  <div
                    className="fixed inset-0 z-40 bg-black/20 sm:hidden"
                    onClick={() => setUserMenuOpen(false)}
                  />
                  <div
                    className="fixed left-3 right-3 top-[68px] max-w-xs mx-auto sm:absolute sm:inset-x-auto sm:right-0 sm:top-auto sm:mt-2 sm:w-64 sm:max-w-[calc(100vw-20px)] bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 rounded-2xl sm:rounded-xl shadow-xl py-1.5 z-50 animate-fadeIn"
                    onMouseLeave={() => setUserMenuOpen(false)}
                  >
                  <div className="px-3.5 py-2.5 border-b border-slate-200 dark:border-slate-800">
                    <p className="text-xs font-bold text-slate-900 dark:text-white">{user.full_name}</p>
                    <p className="text-[11px] text-slate-500 dark:text-slate-400 truncate">{user.email}</p>
                    <div className="mt-1.5 flex items-center gap-2 flex-wrap">
                      <span className="px-2 py-0.5 rounded text-[9px] font-bold bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-400 border border-emerald-200 dark:border-emerald-800">
                        {org?.plan_tier || 'Enterprise Plan'}
                      </span>
                      <span className="lg:hidden text-[10px] text-slate-500 font-medium">Node: {osName}</span>
                    </div>
                  </div>

                  {/* Quick System Tools inside user menu on mobile */}
                  <div className="py-1 border-b border-slate-100 dark:border-slate-800 sm:hidden">
                    <button
                      onClick={() => {
                        setUserMenuOpen(false);
                        setUpdateModalOpen(true);
                      }}
                      className="w-full px-3.5 py-1.5 text-xs text-left text-emerald-600 dark:text-emerald-400 hover:bg-emerald-50 dark:hover:bg-emerald-950/40 flex items-center gap-2 cursor-pointer font-medium"
                    >
                      <RotateCw className="w-3.5 h-3.5" />
                      <span>Check Updates</span>
                    </button>
                    <button
                      onClick={() => {
                        setUserMenuOpen(false);
                        setFixModalOpen(true);
                        executeFix();
                      }}
                      className="w-full px-3.5 py-1.5 text-xs text-left text-orange-600 dark:text-orange-400 hover:bg-orange-50 dark:hover:bg-orange-950/40 flex items-center gap-2 cursor-pointer font-medium"
                    >
                      <Wrench className="w-3.5 h-3.5" />
                      <span>Panel Diagnostics</span>
                    </button>
                    <button
                      onClick={() => {
                        setUserMenuOpen(false);
                        setRestartModalOpen(true);
                      }}
                      className="w-full px-3.5 py-1.5 text-xs text-left text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 flex items-center gap-2 cursor-pointer font-medium"
                    >
                      <Power className="w-3.5 h-3.5" />
                      <span>Restart Services</span>
                    </button>
                  </div>

                  <div className="py-1">
                    <button
                      onClick={() => {
                        setUserMenuOpen(false);
                        router.push('/settings');
                      }}
                      className="w-full px-3.5 py-1.5 text-xs text-left text-slate-800 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 flex items-center gap-2 cursor-pointer"
                    >
                      <span>System Settings</span>
                    </button>
                    <button
                      onClick={() => {
                        setUserMenuOpen(false);
                        router.push('/api-keys');
                      }}
                      className="w-full px-3.5 py-1.5 text-xs text-left text-slate-800 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 flex items-center gap-2 cursor-pointer"
                    >
                      <span>API Credentials</span>
                    </button>
                    <button
                      onClick={() => {
                        setUserMenuOpen(false);
                        router.push('/audit-logs');
                      }}
                      className="w-full px-3.5 py-1.5 text-xs text-left text-slate-800 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 flex items-center gap-2 cursor-pointer"
                    >
                      <span>Activity Logs</span>
                    </button>
                  </div>

                  <div className="pt-1 border-t border-slate-200 dark:border-slate-800">
                    <button
                      onClick={handleLogout}
                      className="w-full px-3.5 py-1.5 text-xs text-left text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 flex items-center gap-2 font-medium cursor-pointer"
                    >
                      <span>Sign out</span>
                    </button>
                  </div>
                </div>
              </>
            )}
            </div>
          ) : (
            <div className="w-8 h-8 rounded-full bg-slate-200 dark:bg-slate-800 animate-pulse" />
          )}

        </div>
      </header>

      {/* Restart Modal */}
      {restartModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-4 bg-black/60 backdrop-blur-xs animate-fadeIn overflow-y-auto">
          <div className="bg-white dark:bg-[#0B1120] border border-slate-200 dark:border-slate-800 rounded-xl w-full max-w-md shadow-2xl overflow-hidden p-4 sm:p-6 space-y-4 max-h-[92vh] overflow-y-auto">
            <div className="flex items-center justify-between">
              <h3 className="text-sm sm:text-base font-bold text-slate-900 dark:text-white flex items-center gap-2">
                <Power className="w-5 h-5 text-rose-600 flex-shrink-0" />
                <span>Restart Services or Server</span>
              </h3>
              <button
                onClick={() => setRestartModalOpen(false)}
                className="w-7 h-7 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center justify-center cursor-pointer flex-shrink-0"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <p className="text-xs text-slate-600 dark:text-slate-400">
              Select what you want to restart. Virtual host connections will reload gracefully without dropping traffic.
            </p>

            <div className="space-y-2">
              {[
                { id: 'panel', label: 'Restart Hostvra Control Panel', desc: 'Fast reload of control plane API & UI' },
                { id: 'nginx', label: 'Restart Web Server (Nginx / OpenLiteSpeed)', desc: 'Reload virtual hosts and SSL certificates' },
                { id: 'server', label: 'Reboot Server Node (Hardware Reboot)', desc: 'Full operating system reboot' },
              ].map((opt) => (
                <label
                  key={opt.id}
                  onClick={() => setRestartTarget(opt.id as any)}
                  className={`flex items-start gap-3 p-3 rounded-lg border cursor-pointer transition ${
                    restartTarget === opt.id
                      ? 'bg-rose-50 dark:bg-rose-950/30 border-rose-500 text-slate-900 dark:text-white'
                      : 'border-slate-200 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800/50'
                  }`}
                >
                  <input
                    type="radio"
                    name="restart_choice"
                    checked={restartTarget === opt.id}
                    onChange={() => {}}
                    className="mt-1 text-rose-600 focus:ring-rose-500 cursor-pointer"
                  />
                  <div>
                    <p className="text-xs font-bold text-slate-900 dark:text-white">{opt.label}</p>
                    <p className="text-[11px] text-slate-500 dark:text-slate-400">{opt.desc}</p>
                  </div>
                </label>
              ))}
            </div>

            <div className="flex items-center justify-end gap-3 pt-2">
              <button
                onClick={() => setRestartModalOpen(false)}
                className="px-4 py-2 rounded-lg bg-white dark:bg-slate-800 border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-semibold hover:bg-slate-50 dark:hover:bg-slate-700 transition cursor-pointer"
              >
                Cancel
              </button>
              <button
                onClick={executeRestart}
                disabled={restarting}
                className="px-5 py-2 rounded-lg bg-rose-600 hover:bg-rose-700 active:bg-rose-800 text-white text-xs font-bold shadow-xs transition cursor-pointer disabled:opacity-50"
              >
                {restarting ? 'Restarting...' : 'Confirm Restart'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Fix Diagnostics Modal */}
      {fixModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-4 bg-black/60 backdrop-blur-xs animate-fadeIn overflow-y-auto">
          <div className="bg-white dark:bg-[#0B1120] border border-slate-200 dark:border-slate-800 rounded-xl w-full max-w-lg shadow-2xl overflow-hidden p-4 sm:p-6 space-y-4 max-h-[92vh] overflow-y-auto">
            <div className="flex items-center justify-between">
              <h3 className="text-sm sm:text-base font-bold text-slate-900 dark:text-white flex items-center gap-2">
                <Wrench className="w-5 h-5 text-orange-600 flex-shrink-0" />
                <span>Panel Diagnostics</span>
              </h3>
              <button
                onClick={() => setFixModalOpen(false)}
                className="w-7 h-7 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center justify-center cursor-pointer flex-shrink-0"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <p className="text-xs text-slate-600 dark:text-slate-400">
              Read-only checks for Hostvra directories and web server configuration syntax.
            </p>

            <div className="p-3 sm:p-4 rounded-lg bg-slate-900 dark:bg-[#090D16] border border-slate-800 font-mono text-xs text-slate-200 space-y-1.5 min-h-[140px] max-h-[220px] overflow-y-auto">
              {fixLogs.map((log, i) => (
                <p key={i} className={log.startsWith('PASS ') || log === 'Checks passed' ? 'text-emerald-400' : 'text-amber-300'}>
                  {log}
                </p>
              ))}
              {fixing && (
                <div className="flex items-center gap-2 text-emerald-400 animate-pulse pt-2">
                  <RotateCw className="w-3.5 h-3.5 animate-spin" />
                  <span>Running checks…</span>
                </div>
              )}
            </div>

            <div className="flex justify-end pt-2">
              <button
                onClick={() => setFixModalOpen(false)}
                disabled={fixing}
                className="px-5 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-700 active:bg-emerald-800 text-white text-xs font-bold transition shadow-xs cursor-pointer disabled:opacity-50"
              >
                Done
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Update Check Modal */}
      {updateModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-4 bg-black/60 backdrop-blur-xs animate-fadeIn overflow-y-auto">
          <div className="bg-white dark:bg-[#0B1120] border border-slate-200 dark:border-slate-800 rounded-xl w-full max-w-md shadow-2xl overflow-hidden p-4 sm:p-6 space-y-4 max-h-[92vh] overflow-y-auto">
            <div className="flex items-center justify-between">
              <h3 className="text-sm sm:text-base font-bold text-slate-900 dark:text-white flex items-center gap-2">
                <RotateCw className="w-5 h-5 text-emerald-600 flex-shrink-0" />
                <span>Hostvra System Updates</span>
              </h3>
              <button
                onClick={() => setUpdateModalOpen(false)}
                className="w-7 h-7 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center justify-center cursor-pointer flex-shrink-0"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="p-3.5 sm:p-4 rounded-lg bg-slate-50 dark:bg-[#131B2E] border border-slate-200 dark:border-slate-800 text-xs space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-slate-600 dark:text-slate-400">Installed Version:</span>
                <span className="font-mono font-bold text-slate-900 dark:text-white">{version?.api_version || 'Not checked'}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-slate-600 dark:text-slate-400">Release Channel:</span>
                <span className="text-emerald-600 dark:text-emerald-400 font-semibold">{version?.channel || 'Not checked'}</span>
              </div>
              <p className="text-slate-800 dark:text-slate-200 pt-2 border-t border-slate-200 dark:border-slate-700/80">
                {updateStatus}
              </p>
            </div>

            <div className="flex flex-col-reverse sm:flex-row justify-between items-stretch sm:items-center gap-2.5 pt-2">
              <button
                onClick={executeCheckUpdate}
                disabled={checkingUpdate}
                className="px-4 py-2 rounded-lg bg-white dark:bg-slate-800 border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-semibold hover:bg-slate-50 dark:hover:bg-slate-700 transition flex items-center justify-center gap-1.5 cursor-pointer"
              >
                <RotateCw className={`w-3.5 h-3.5 ${checkingUpdate ? 'animate-spin' : ''}`} />
                <span>Check for Updates</span>
              </button>

              <button
                onClick={() => setUpdateModalOpen(false)}
                className="px-5 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-700 active:bg-emerald-800 text-white text-xs font-bold transition shadow-xs cursor-pointer text-center"
              >
                Close
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Real-Time Global Command Palette / Spotlight Search */}
      <GlobalSearchModal
        isOpen={searchModalOpen}
        onClose={() => setSearchModalOpen(false)}
        onTriggerRestart={() => setRestartModalOpen(true)}
        onTriggerFix={() => {
          setFixModalOpen(true);
          executeFix();
        }}
        onTriggerUpdate={() => setUpdateModalOpen(true)}
      />
    </>
  );
}

