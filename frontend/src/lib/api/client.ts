import createClient from 'openapi-fetch';
import type { components, paths } from './schema.d.ts';

export type AuthUser = components['schemas']['AuthUserResponse'];
export type ApiError = components['schemas']['APIError'];
export type ApiErrorDetail = components['schemas']['Detail'];

export type ApiClient = ReturnType<typeof createApiClient>;

export function createApiClient(customFetch?: typeof fetch) {
  return createClient<paths>({
    baseUrl: '',
    credentials: 'same-origin',
    ...(customFetch ? { fetch: customFetch } : {})
  });
}

export const apiClient = createApiClient();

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

export function resolvePostAuthPath(user: AuthUser): '/admin' | '/' {
  return user.role === 'admin' ? '/admin' : '/';
}

export function computeRouteRedirect(user: AuthUser | null, pathname: string): string | null {
  if (!user) {
    return pathname === '/login' ? null : '/login';
  }
  if (pathname === '/login') {
    return resolvePostAuthPath(user);
  }
  if (user.role === 'admin' && pathname === '/') {
    return '/admin';
  }
  if (user.role !== 'admin' && (pathname === '/admin' || pathname.startsWith('/admin/'))) {
    return '/';
  }
  return null;
}
