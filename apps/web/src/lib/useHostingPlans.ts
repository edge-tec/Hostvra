import { useEffect, useState } from 'react';
import { apiFetch, type HostingPlan } from './api';

export function useHostingPlans() {
  const [plans, setPlans] = useState<HostingPlan[]>([]);
  const [loading, setLoading] = useState(true);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let active = true;
    apiFetch<HostingPlan[]>('/api/v1/billing/plans')
      .then(({ data }) => {
        if (active && Array.isArray(data)) setPlans(data);
      })
      .catch(() => { if (active) setPlans([]); })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [attempt]);
  function retry() {
    setLoading(true);
    setAttempt(n => n + 1);
  }
  return { plans, loading, retry };
}
