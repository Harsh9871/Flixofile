import { HttpClient } from '@angular/common/http';
import { inject, Injectable, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { SessionResponse } from './models';

export type AuthStatus = 'loading' | 'authenticated' | 'unauthenticated';

@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);

  readonly status = signal<AuthStatus>('loading');
  readonly csrfToken = signal<string | null>(null);
  readonly readOnly = signal<boolean>(false);

  async checkSession(): Promise<void> {
    try {
      const res = await firstValueFrom(this.http.get<SessionResponse>('/api/auth/session'));
      this.applySession(res);
    } catch {
      this.markUnauthenticated();
    }
  }

  async login(username: string, password: string): Promise<void> {
    const res = await firstValueFrom(
      this.http.post<SessionResponse>('/api/auth/login', { username, password }),
    );
    this.applySession(res);
  }

  async logout(): Promise<void> {
    try {
      await firstValueFrom(this.http.post<SessionResponse>('/api/auth/logout', {}));
    } finally {
      this.markUnauthenticated();
    }
  }

  markUnauthenticated(): void {
    this.status.set('unauthenticated');
    this.csrfToken.set(null);
  }

  private applySession(res: SessionResponse): void {
    this.readOnly.set(res.readOnly);
    if (res.authenticated) {
      this.csrfToken.set(res.csrfToken ?? null);
      this.status.set('authenticated');
      return;
    }
    this.markUnauthenticated();
  }
}
