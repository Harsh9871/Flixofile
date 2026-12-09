export interface SessionResponse {
  authenticated: boolean;
  csrfToken?: string;
  expiresAt?: string;
  readOnly: boolean;
}

export interface FsEntry {
  name: string;
  path: string;
  isDir: boolean;
  size: number;
  modTime: string;
}

export interface ListResponse {
  path: string;
  readOnly: boolean;
  entries: FsEntry[];
}
