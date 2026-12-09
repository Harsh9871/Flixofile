import { HttpClient, HttpParams } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { Observable } from 'rxjs';
import { FileContentResponse, ListResponse, SaveFileResponse } from './models';

@Injectable({ providedIn: 'root' })
export class FsService {
  private readonly http = inject(HttpClient);

  list(path: string): Observable<ListResponse> {
    const normalized = path === '.' ? '' : path;
    const params = normalized ? new HttpParams().set('path', normalized) : undefined;
    return this.http.get<ListResponse>('/api/fs/list', { params });
  }

  getFile(path: string): Observable<FileContentResponse> {
    const params = new HttpParams().set('path', path);
    return this.http.get<FileContentResponse>('/api/fs/file', { params });
  }

  saveFile(path: string, content: string): Observable<SaveFileResponse> {
    return this.http.put<SaveFileResponse>('/api/fs/file', { path, content });
  }
}
