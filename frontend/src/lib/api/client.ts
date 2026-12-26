import createClient from 'openapi-fetch';
import type { components, paths } from './schema.d.ts';

export type AuthUser = components['schemas']['AuthUserResponse'];
export type AdminUser = components['schemas']['AdminUserResponse'];
export type ProfileData = components['schemas']['GetProfileOutputBody'];
export type ProfileBasics = components['schemas']['ProfileBasicsResponse'];
export type PutBasicsBody = components['schemas']['PutBasicsInputBody'];
export type ProfileSection = components['schemas']['ProfileSectionResponse'];
export type ProfileEntry = components['schemas']['ProfileEntryResponse'];
export type EntryTypeDefinition = components['schemas']['EntryTypeDefinitionResponse'];
export type FieldDefinition = components['schemas']['FieldDefinitionResponse'];
export type EntryData = components['schemas']['CreateEntryInputBody']['data'];
export type ApiToken = components['schemas']['ApiTokenResponse'];
export type ListTokensData = components['schemas']['ListAPITokensOutputBody'];
export type CreateTokenBody = components['schemas']['CreateAPITokenInputBody'];
export type CreateTokenResult = components['schemas']['CreateAPITokenOutputBody'];
export type DocumentHead = components['schemas']['DocumentHead'];
export type DocumentView = components['schemas']['GetDocumentOutputBody'];
export type RevisionSummary = components['schemas']['RevisionSummaryResponse'];
export type RevisionList = components['schemas']['ListRevisionsOutputBody'];
export type RevisionDetail = components['schemas']['RevisionDetailResponse'];
export type ProfileSnapshot = components['schemas']['ProfileSnapshotResponse'];
export type RestoreRequest = components['schemas']['RestoreInputBody'];
export type ApiError = components['schemas']['APIError'];
export type ApiErrorDetail = components['schemas']['Detail'];

export type ApiClient = ReturnType<typeof createApiClient>;

// memberId is the member the calling page's data was loaded for. It stays per client and is never
// held at module level, so a page cannot read or write as someone who has since signed in.
export function createApiClient(customFetch?: typeof fetch, memberId?: string) {
  return createClient<paths>({
    baseUrl: '',
    credentials: 'same-origin',
    ...(customFetch ? { fetch: customFetch } : {}),
    ...(memberId ? { headers: { 'X-Chitragupta-Member': memberId } } : {})
  });
}

// Only for the calls the member check exempts; everything else needs a member-bound client.
export const apiClient = createClient<Pick<paths, '/api/v1/auth/login' | '/api/v1/auth/logout'>>({
  baseUrl: '',
  credentials: 'same-origin'
});

export function formatLoginError(status: number, error: ApiError | undefined): string {
  if (status === 429) {
    const retryAfter = error?.details?.[0]?.retry_after_s;
    if (typeof retryAfter === 'number' && retryAfter > 0) {
      const unit = retryAfter === 1 ? 'second' : 'seconds';
      return `Too many sign-in attempts. Try again in ${retryAfter} ${unit}.`;
    }
    return 'Too many sign-in attempts. Try again shortly.';
  }
  if (status === 401) {
    return 'Username or password is not correct.';
  }
  if (status === 400) {
    const firstDetail = error?.details?.[0];
    if (firstDetail?.field === 'username') {
      return 'Username must be 3 to 32 characters using lowercase letters, numbers, underscores, dots, or hyphens.';
    }
    if (firstDetail?.field === 'password') {
      return 'Enter your password to continue.';
    }
    return error?.message || 'Check your username and password and try again.';
  }
  if (status === 403) {
    return error?.message || 'Sign-in was blocked for this origin.';
  }
  return error?.message || 'Could not complete sign-in. Try again.';
}

export function resolvePostAuthPath(user: AuthUser): '/admin' | '/profile' | '/change-password' {
  if (user.must_change_password) return '/change-password';
  return user.role === 'admin' ? '/admin' : '/profile';
}

export function computeRouteRedirect(user: AuthUser | null, pathname: string): string | null {
  if (!user) {
    return pathname === '/login' ? null : '/login';
  }
  // The server gates every other route too; this only keeps the SPA from showing dead screens.
  if (user.must_change_password) {
    return pathname === '/change-password' ? null : '/change-password';
  }
  if (pathname === '/login') {
    return resolvePostAuthPath(user);
  }
  if (
    user.role === 'admin' &&
    (pathname === '/' ||
      pathname === '/profile' ||
      pathname.startsWith('/profile/') ||
      pathname === '/tokens' ||
      pathname.startsWith('/tokens/') ||
      pathname === '/documents' ||
      pathname.startsWith('/documents/'))
  ) {
    return '/admin';
  }
  if (
    user.role !== 'admin' &&
    (pathname === '/' || pathname === '/admin' || pathname.startsWith('/admin/'))
  ) {
    return '/profile';
  }
  return null;
}

// errors.v1 section 4: the gate is a 403 `forbidden` whose first detail field is must_change_password.
export function isPasswordChangeGate(status: number, error: ApiError | undefined): boolean {
  return (
    status === 403 &&
    error?.code === 'forbidden' &&
    error.details?.[0]?.field === 'must_change_password'
  );
}

export const MEMBER_CONFLICT_NOTICE =
  'The active account could not be confirmed. Reload and try again.';

// A 409 whose first detail field is `member` means the request was refused because the signed-in
// account differs from the one the page was loaded for. It must be checked before any other 409.
export function isMemberConflict(status: number, error: ApiError | undefined): boolean {
  return status === 409 && error?.details?.[0]?.field === 'member';
}

export type Refusal = 'gate' | 'member' | 'session' | null;

// One reading of the refusals every request treats alike: the password gate, a refused account
// check (409 member) and an ended session. Check it before any other status.
export function refusal(status: number, error: ApiError | undefined): Refusal {
  if (isPasswordChangeGate(status, error)) return 'gate';
  if (isMemberConflict(status, error)) return 'member';
  return status === 401 ? 'session' : null;
}

// The member on the page can no longer be shown anything of theirs.
export function isAccountRefused(status: number, error: ApiError | undefined): boolean {
  const refused = refusal(status, error);
  return refused === 'member' || refused === 'session';
}

const USERNAME_RULE =
  'Username must be 3 to 32 characters using lowercase letters, numbers, underscores, dots, or hyphens.';

export function formatChangePasswordError(status: number, error: ApiError | undefined): string {
  if (isMemberConflict(status, error)) return MEMBER_CONFLICT_NOTICE;
  if (status === 400) {
    const field = error?.details?.[0]?.field;
    if (field === 'current_password') return 'Current password is not correct.';
    if (field === 'new_password') {
      return 'New password must be at least 12 characters and different from the current one.';
    }
    return error?.message || 'Check the password fields and try again.';
  }
  if (status === 401) return 'Your session has ended. Sign in again.';
  if (status === 403) return error?.message || 'The change was blocked for this origin.';
  return 'Could not change the password. Try again.';
}

export function formatCreateUserError(status: number, error: ApiError | undefined): string {
  if (isMemberConflict(status, error)) return MEMBER_CONFLICT_NOTICE;
  if (status === 409) return 'That username is already taken. Choose a different one.';
  if (status === 400) {
    return error?.details?.[0]?.field === 'username'
      ? USERNAME_RULE
      : error?.message || 'Check the username and try again.';
  }
  if (status === 401) return 'Your session has ended. Sign in again.';
  if (status === 403) return 'You do not have access to create users.';
  return 'Could not create the user. Try again.';
}

export function formatCreateTokenError(status: number, error: ApiError | undefined): string {
  if (isMemberConflict(status, error)) return MEMBER_CONFLICT_NOTICE;
  if (status === 400) {
    const detail = error?.details?.[0];
    if (detail?.message) return detail.message;
    return error?.message || 'Check the token fields and try again.';
  }
  if (status === 401) return 'Your session has ended. Sign in again.';
  if (status === 403) return 'You do not have access to create API tokens.';
  return 'Could not create the API token. Try again.';
}
