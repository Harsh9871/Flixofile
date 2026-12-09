import { HttpClient, HttpParams } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { Observable } from 'rxjs';
import {
  EntryResponse,
  FileContentResponse,
  ListResponse,
  SaveFileResponse,
  SearchResponse,
  UploadResponse,
} from './models';

@Injectable({ providedIn: 'root' })
export class FsService {
  private readonly http = inject(HttpClient);

  list(path: string): Observable<ListResponse> {
    const normalized = path === '.' ? '' : path;
    const params = normalized ? new HttpParams().set('path', normalized) : undefined;
    return this.http.get<ListResponse>('/api/fs/list', { params });
  }

  search(query: string): Observable<SearchResponse> {
    const params = new HttpParams().set('q', query);
    return this.http.get<SearchResponse>('/api/fs/search', { params });
  }

  getFile(path: string): Observable<FileContentResponse> {
    const params = new HttpParams().set('path', path);
    return this.http.get<FileContentResponse>('/api/fs/file', { params });
  }

  saveFile(path: string, content: string): Observable<SaveFileResponse> {
    return this.http.put<SaveFileResponse>('/api/fs/file', { path, content });
  }

  create(path: string, isDir: boolean): Observable<EntryResponse> {
    return this.http.post<EntryResponse>('/api/fs/create', { path, isDir });
  }

  rename(oldPath: string, newPath: string): Observable<EntryResponse> {
    return this.http.post<EntryResponse>('/api/fs/rename', { oldPath, newPath });
  }

  delete(path: string): Observable<{ deleted: string }> {
    const params = new HttpParams().set('path', path);
    return this.http.delete<{ deleted: string }>('/api/fs/delete', { params });
  }

  upload(dir: string, files: File[]): Observable<UploadResponse> {
    const normalized = dir === '.' ? '' : dir;
    const params = normalized ? new HttpParams().set('dir', normalized) : undefined;
    const form = new FormData();
    for (const file of files) {
      form.append('files', file, file.name);
    }
    return this.http.post<UploadResponse>('/api/fs/upload', form, { params });
  }

  downloadUrl(path: string): string {
    return `/api/fs/download?path=${encodeURIComponent(path)}`;
  }

  rawUrl(path: string): string {
    return `/api/fs/raw?path=${encodeURIComponent(path)}`;
  }
}
