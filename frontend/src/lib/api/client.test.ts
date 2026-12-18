import { describe, expect, it } from 'vitest';
import {
  computeRouteRedirect,
  createApiClient,
  formatChangePasswordError,
  formatCreateTokenError,
  formatCreateUserError,
  formatLoginError,
  isMemberConflict,
  isPasswordChangeGate,
  resolvePostAuthPath,
  type AuthUser
} from './client.ts';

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
    expect(computeRouteRedirect(null, '/profile')).toBe('/login');
    expect(computeRouteRedirect(null, '/login')).toBeNull();
  });

  it('lands signed-in admins at /admin and members at /profile without looping', () => {
    expect(computeRouteRedirect(adminUser, '/login')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/profile')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/profile/extra')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/tokens')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/tokens/extra')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/documents')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/documents/abc')).toBe('/admin');
    expect(computeRouteRedirect(adminUser, '/admin')).toBeNull();

    expect(computeRouteRedirect(memberUser, '/login')).toBe('/profile');
    expect(computeRouteRedirect(memberUser, '/')).toBe('/profile');
    expect(computeRouteRedirect(memberUser, '/admin')).toBe('/profile');
    expect(computeRouteRedirect(memberUser, '/admin/users')).toBe('/profile');
    expect(computeRouteRedirect(memberUser, '/profile')).toBeNull();
    expect(computeRouteRedirect(memberUser, '/tokens')).toBeNull();
    expect(computeRouteRedirect(memberUser, '/documents/abc')).toBeNull();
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

describe('forced password change', () => {
  const gatedMember: AuthUser = { ...memberUser, must_change_password: true };
  const gatedAdmin: AuthUser = { ...adminUser, must_change_password: true };

  it('keeps a gated user on /change-password from every other route', () => {
    for (const user of [gatedMember, gatedAdmin]) {
      expect(computeRouteRedirect(user, '/')).toBe('/change-password');
      expect(computeRouteRedirect(user, '/login')).toBe('/change-password');
      expect(computeRouteRedirect(user, '/admin')).toBe('/change-password');
      expect(computeRouteRedirect(user, '/profile')).toBe('/change-password');
      expect(computeRouteRedirect(user, '/change-password')).toBeNull();
    }
  });

  it('lets a signed-in user open /change-password voluntarily, but not a signed-out one', () => {
    expect(computeRouteRedirect(memberUser, '/change-password')).toBeNull();
    expect(computeRouteRedirect(adminUser, '/change-password')).toBeNull();
    expect(computeRouteRedirect(null, '/change-password')).toBe('/login');
  });

  it('sends a gated user to /change-password after sign-in', () => {
    expect(resolvePostAuthPath(gatedMember)).toBe('/change-password');
    expect(resolvePostAuthPath(gatedAdmin)).toBe('/change-password');
    expect(resolvePostAuthPath(memberUser)).toBe('/profile');
    expect(resolvePostAuthPath(adminUser)).toBe('/admin');
  });
});

describe('formatChangePasswordError', () => {
  it('maps each rejected field to a specific message', () => {
    const detail = (field: string) => ({
      code: 'invalid_input',
      message: 'x',
      details: [{ field }]
    });
    expect(formatChangePasswordError(400, detail('current_password'))).toBe(
      'Current password is not correct.'
    );
    expect(formatChangePasswordError(400, detail('new_password'))).toBe(
      'New password must be at least 12 characters and different from the current one.'
    );
  });

  it('does not describe a lost session as a wrong password', () => {
    expect(formatChangePasswordError(401, undefined)).toBe(
      'Your session has ended. Sign in again.'
    );
    expect(formatChangePasswordError(500, undefined)).toBe(
      'Could not change the password. Try again.'
    );
  });
});

describe('formatCreateUserError', () => {
  it('explains a taken or invalid username', () => {
    expect(formatCreateUserError(409, { code: 'conflict', message: 'taken' })).toBe(
      'That username is already taken. Choose a different one.'
    );
    expect(
      formatCreateUserError(400, {
        code: 'invalid_input',
        message: 'x',
        details: [{ field: 'username' }]
      })
    ).toBe(
      'Username must be 3 to 32 characters using lowercase letters, numbers, underscores, dots, or hyphens.'
    );
  });

  it('falls back for other failures', () => {
    expect(formatCreateUserError(403, undefined)).toBe('You do not have access to create users.');
    expect(formatCreateUserError(500, undefined)).toBe('Could not create the user. Try again.');
  });
});

describe('formatCreateTokenError', () => {
  it('surfaces validation detail messages and handles auth errors', () => {
    expect(
      formatCreateTokenError(400, {
        code: 'invalid_input',
        message: 'Some fields are not valid',
        details: [
          {
            field: 'expires_in_seconds',
            message: 'Tokens with profile:write cannot exceed 24h0m0s'
          }
        ]
      })
    ).toBe('Tokens with profile:write cannot exceed 24h0m0s');
    expect(formatCreateTokenError(401, undefined)).toBe('Your session has ended. Sign in again.');
    expect(formatCreateTokenError(403, undefined)).toBe(
      'You do not have access to create API tokens.'
    );
  });
});

describe('isPasswordChangeGate', () => {
  const gate = {
    code: 'forbidden',
    message: 'Change your password to continue',
    details: [{ field: 'must_change_password' }]
  };

  it('recognizes only the forbidden response that names must_change_password', () => {
    expect(isPasswordChangeGate(403, gate)).toBe(true);
    expect(isPasswordChangeGate(403, { code: 'forbidden', message: 'no' })).toBe(false);
    expect(isPasswordChangeGate(401, gate)).toBe(false);
    expect(isPasswordChangeGate(403, { ...gate, code: 'unauthorized' })).toBe(false);
    expect(isPasswordChangeGate(403, undefined)).toBe(false);
  });
});

describe('createApiClient member header', () => {
  async function sentHeader(memberId?: string): Promise<string | null> {
    let sent: Request | undefined;
    const client = createApiClient(async (input) => {
      sent = input as Request;
      return new Response(null, { status: 204 });
    }, memberId);
    // Node cannot build a Request from a relative URL.
    await client.GET('/api/v1/profile', { baseUrl: 'http://app.test' });
    return sent!.headers.get('X-Chitragupta-Member');
  }

  it('sends the member the page data was loaded for', async () => {
    expect(await sentHeader(memberUser.id)).toBe(memberUser.id);
  });

  it('sends no member header when none is given', async () => {
    expect(await sentHeader()).toBeNull();
  });
});

describe('isMemberConflict', () => {
  const detail = (field: string) => ({
    code: 'conflict',
    message: 'conflict',
    details: [{ field, message: 'x' }]
  });

  it('matches a 409 whose first detail is the member field', () => {
    expect(isMemberConflict(409, detail('member') as never)).toBe(true);
  });

  it('rejects other 409 fields', () => {
    expect(isMemberConflict(409, detail('expected_version') as never)).toBe(false);
    expect(isMemberConflict(409, detail('username') as never)).toBe(false);
    expect(isMemberConflict(409, undefined)).toBe(false);
  });

  it('rejects non-409 statuses', () => {
    expect(isMemberConflict(403, detail('member') as never)).toBe(false);
    expect(isMemberConflict(400, detail('member') as never)).toBe(false);
  });
});

describe('member conflict precedence in 409 formatters', () => {
  const member = {
    code: 'conflict',
    message: 'x',
    details: [{ field: 'member', message: 'x' }]
  } as never;
  const notice = 'The active account could not be confirmed. Reload and try again.';

  it('shows the account notice instead of the duplicate-username copy', () => {
    expect(formatCreateUserError(409, member)).toBe(notice);
    expect(formatCreateUserError(409, undefined)).toBe(
      'That username is already taken. Choose a different one.'
    );
  });

  it('shows the account notice for password and token writes', () => {
    expect(formatChangePasswordError(409, member)).toBe(notice);
    expect(formatCreateTokenError(409, member)).toBe(notice);
  });
});
