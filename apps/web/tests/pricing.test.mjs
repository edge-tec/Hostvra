import test from 'node:test';
import assert from 'node:assert/strict';
import { annualPrice, selectPlan, localDestination } from '../src/lib/pricing.mjs';

const plans = [{id: '1', slug: 'starter'}, {id: '2', slug: 'business'}];

test('annual price respects the configured rate', () => {
  assert.equal(annualPrice({price_monthly: 10, price_yearly: 95}), 95);
});
test('missing annual price uses ten monthly payments like checkout', () => {
  assert.equal(annualPrice({price_monthly: 4.99, price_yearly: 0}), 49.9);
});
test('selects by ID or slug and defaults only without a selection', () => {
  assert.equal(selectPlan(plans, '2'), plans[1]);
  assert.equal(selectPlan(plans, 'business'), plans[1]);
  assert.equal(selectPlan(plans, null), plans[0]);
  assert.equal(selectPlan(plans, 'retired'), undefined);
  assert.equal(selectPlan([], null), undefined);
});
test('preserves local order details across sign-in', () => {
  const path = '/order?plan=2&cycle=yearly&domain=example.org';
  assert.equal(localDestination(path), path);
  for (const value of [null, '//example.org', '/\\example.org', 'https://example.org']) {
    assert.equal(localDestination(value), null);
  }
});
