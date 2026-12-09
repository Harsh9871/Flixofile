import { HttpClient, HttpParams } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { Observable } from 'rxjs';
import { ListResponse } from './models';

@Injectable({ providedIn: 'root' })
export class FsService {
  private readonly http = inject(HttpClient);

  list(path: string): Observable<ListResponse> {
    const normalized = path === '.' ? '' : path;
    const params = normalized ? new HttpParams().set('path', normalized) : undefined;
    return this.http.get<ListResponse>('/api/fs/list', { params });
  }
}
