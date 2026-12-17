export function annualPrice(plan) {
  return plan.price_yearly > 0 ? plan.price_yearly : Math.round(plan.price_monthly * 1000) / 100;
}

export function selectPlan(plans, requested) {
  if (!requested) return plans[0];
  return plans.find(plan => plan.id === requested || plan.slug === requested);
}

export function localDestination(path) {
  return path?.startsWith('/') && !/^\/[/\\]|[\x00-\x1f]/.test(path) ? path : null;
}
