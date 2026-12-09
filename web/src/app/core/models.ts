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

export interface SearchResponse {
  query: string;
  entries: FsEntry[];
}

export interface EntryResponse {
  entry: FsEntry;
}

export interface UploadResponse {
  uploaded: FsEntry[];
}

export type FileKind = 'text' | 'image' | 'pdf' | 'binary';

export interface FileContentResponse {
  path: string;
  name: string;
  size: number;
  modTime: string;
  kind: FileKind;
  language?: string;
  mimeType: string;
  editable: boolean;
  tooLargeForEditor?: boolean;
  content?: string;
}

export interface SaveFileResponse {
  saved: boolean;
  entry: FsEntry;
}
