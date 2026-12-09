import { HttpErrorResponse } from '@angular/common/http';
import { Component, computed, inject, OnInit, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { FsService } from '../../core/fs.service';
import { FileContentResponse, FsEntry } from '../../core/models';
import { MonacoEditorComponent } from '../editor/monaco-editor.component';

export interface BreadcrumbSegment {
  label: string;
  path: string;
}

@Component({
  selector: 'app-browser',
  imports: [MonacoEditorComponent],
  templateUrl: './browser.component.html',
})
export class BrowserComponent implements OnInit {
  protected readonly auth = inject(AuthService);
  private readonly fs = inject(FsService);

  protected readonly currentPath = signal<string>('.');
  protected readonly entries = signal<FsEntry[]>([]);
  protected readonly selectedEntry = signal<FsEntry | null>(null);
  protected readonly loading = signal<boolean>(false);
  protected readonly errorMessage = signal<string | null>(null);

  protected readonly fileLoading = signal<boolean>(false);
  protected readonly activeFile = signal<FileContentResponse | null>(null);
  protected readonly editorContent = signal<string>('');
  protected readonly savedContent = signal<string>('');
  protected readonly saving = signal<boolean>(false);
  protected readonly saveNotice = signal<string | null>(null);

  protected readonly isDirty = computed(() => {
    const file = this.activeFile();
    return !!file && file.kind === 'text' && this.editorContent() !== this.savedContent();
  });

  protected readonly breadcrumbs = computed<BreadcrumbSegment[]>(() => {
    const raw = this.currentPath();
    const crumbs: BreadcrumbSegment[] = [{ label: 'Root', path: '.' }];
    if (!raw || raw === '.') {
      return crumbs;
    }

    const parts = raw.split('/').filter(Boolean);
    let acc = '';
    for (const part of parts) {
      acc = acc ? `${acc}/${part}` : part;
      crumbs.push({ label: part, path: acc });
    }
    return crumbs;
  });

  protected readonly canGoUp = computed(() => this.currentPath() !== '.');

  ngOnInit(): void {
    void this.loadDirectory('.');
  }

  async loadDirectory(path: string): Promise<void> {
    if (!this.confirmDiscardIfDirty()) {
      return;
    }

    this.loading.set(true);
    this.errorMessage.set(null);

    try {
      const res = await firstValueFrom(this.fs.list(path));
      this.currentPath.set(res.path || '.');
      this.entries.set(res.entries ?? []);
      this.clearOpenFile();
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Failed to load directory contents.'));
    } finally {
      this.loading.set(false);
    }
  }

  openEntry(entry: FsEntry): void {
    if (entry.isDir) {
      void this.loadDirectory(entry.path);
      return;
    }
    void this.openFile(entry);
  }

  async openFile(entry: FsEntry): Promise<void> {
    if (this.selectedEntry()?.path === entry.path) {
      return;
    }
    if (!this.confirmDiscardIfDirty()) {
      return;
    }

    this.selectedEntry.set(entry);
    this.fileLoading.set(true);
    this.errorMessage.set(null);
    this.saveNotice.set(null);
    this.activeFile.set(null);

    try {
      const file = await firstValueFrom(this.fs.getFile(entry.path));
      this.activeFile.set(file);
      const initial = file.content ?? '';
      this.savedContent.set(initial);
      this.editorContent.set(initial);
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Failed to open file.'));
    } finally {
      this.fileLoading.set(false);
    }
  }

  onEditorChange(nextValue: string): void {
    this.editorContent.set(nextValue);
    this.saveNotice.set(null);
  }

  discardChanges(): void {
    this.editorContent.set(this.savedContent());
    this.saveNotice.set(null);
  }

  async saveActiveFile(): Promise<void> {
    const file = this.activeFile();
    if (!file || file.kind !== 'text' || !file.editable || this.saving()) {
      return;
    }

    this.saving.set(true);
    this.errorMessage.set(null);
    this.saveNotice.set(null);

    try {
      const contentToSave = this.editorContent();
      const res = await firstValueFrom(this.fs.saveFile(file.path, contentToSave));
      this.savedContent.set(contentToSave);
      this.activeFile.set({
        ...file,
        size: res.entry.size,
        modTime: res.entry.modTime,
        content: contentToSave,
      });
      this.entries.update((list) =>
        list.map((item) => (item.path === res.entry.path ? res.entry : item)),
      );
      if (this.selectedEntry()?.path === res.entry.path) {
        this.selectedEntry.set(res.entry);
      }
      this.saveNotice.set('Saved');
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Failed to save file.'));
    } finally {
      this.saving.set(false);
    }
  }

  goUp(): void {
    const path = this.currentPath();
    if (!path || path === '.') {
      return;
    }
    const idx = path.lastIndexOf('/');
    const parent = idx === -1 ? '.' : path.slice(0, idx);
    void this.loadDirectory(parent);
  }

  refresh(): void {
    void this.loadDirectory(this.currentPath());
  }

  formatSize(bytes: number, isDir: boolean): string {
    if (isDir) {
      return '—';
    }
    if (bytes < 1024) {
      return `${bytes} B`;
    }
    const units = ['KB', 'MB', 'GB', 'TB'];
    let value = bytes / 1024;
    let unitIndex = 0;
    while (value >= 1024 && unitIndex < units.length - 1) {
      value /= 1024;
      unitIndex++;
    }
    return `${value.toFixed(1)} ${units[unitIndex]}`;
  }

  formatDate(iso: string): string {
    const parsed = new Date(iso);
    if (Number.isNaN(parsed.getTime())) {
      return iso;
    }
    return parsed.toLocaleString();
  }

  private clearOpenFile(): void {
    this.selectedEntry.set(null);
    this.activeFile.set(null);
    this.editorContent.set('');
    this.savedContent.set('');
    this.saveNotice.set(null);
  }

  private confirmDiscardIfDirty(): boolean {
    if (!this.isDirty()) {
      return true;
    }
    return window.confirm('You have unsaved changes. Discard them?');
  }

  private describeError(err: unknown, fallback: string): string {
    if (err instanceof HttpErrorResponse && typeof err.error?.error === 'string') {
      return err.error.error;
    }
    return fallback;
  }
}
