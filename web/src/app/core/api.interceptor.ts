import { HttpErrorResponse, HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { catchError, throwError } from 'rxjs';
import { AuthService } from './auth.service';

const MUTATING_METHODS = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);

export const apiInterceptor: HttpInterceptorFn = (req, next) => {
  if (!req.url.startsWith('/api/')) {
    return next(req);
  }

  const auth = inject(AuthService);
  let headers = req.headers;

  if (MUTATING_METHODS.has(req.method.toUpperCase())) {
    const csrf = auth.csrfToken();
    if (csrf) {
      headers = headers.set('X-CSRF-Token', csrf);
    }
  }

  const apiReq = req.clone({
    withCredentials: true,
    headers,
  });

  return next(apiReq).pipe(
    catchError((err: unknown) => {
      if (
        err instanceof HttpErrorResponse &&
        err.status === 401 &&
        !req.url.startsWith('/api/auth/')
      ) {
        auth.markUnauthenticated();
      }
      return throwError(() => err);
    }),
  );
};
