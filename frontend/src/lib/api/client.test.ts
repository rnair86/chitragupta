import { describe, expect, it } from 'vitest';
import { computeRouteRedirect, formatLoginError, type AuthUser } from './client.ts';

const adminUser: AuthUser = {
  id: '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60',
  username: 'admin',
  role: 'admin',
  must_change_password: false
};

const memberUser: AuthUser = {
  id: '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61',
  username: 'demo',
  role: 'user',
  must_change_password: false
};

describe('computeRouteRedirect', () => {
  it('redirects unauthenticated users to /login except when already there', () => {
    expect(computeRouteRedirect(null, '/')).toBe('/login');
    expect(computeRouteRedirect(null, '/admin')).toBe('/login');
    expect(computeRouteRedirect(null, '/login')).toBeNull();
  });

  it('lands signed-in admins at /admin and members at / without looping', () => {
    expect(computeRouteRedirect(adminUser, '/login')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/admin')).toBeNull();

    expect(computeRouteRedirect(memberUser, '/login')).toBe('/');
    expect(computeRouteRedirect(memberUser, '/admin')).toBe('/');
    expect(computeRouteRedirect(memberUser, '/admin/users')).toBe('/');
    expect(computeRouteRedirect(memberUser, '/')).toBeNull();
  });
});

describe('formatLoginError', () => {
  it('formats 401 generically and 429 with retry guidance', () => {
    expect(formatLoginError(401, { code: 'unauthorized', message: 'bad' })).toBe(
      'Username or password is not correct.'
    );
    expect(
      formatLoginError(429, {
        code: 'rate_limited',
        message: 'Too many sign-in attempts',
        details: [{ retry_after_s: 42 }]
      })
    ).toBe('Too many sign-in attempts. Try again in 42 seconds.');
    expect(
      formatLoginError(429, {
        code: 'rate_limited',
        message: 'Too many sign-in attempts',
        details: [{ retry_after_s: 1 }]
      })
    ).toBe('Too many sign-in attempts. Try again in 1 second.');
  });
});
