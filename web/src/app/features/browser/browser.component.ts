import { HttpErrorResponse } from '@angular/common/http';
import { Component, computed, ElementRef, HostListener, inject, OnInit, signal, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { DomSanitizer, SafeResourceUrl } from '@angular/platform-browser';
import { firstValueFrom } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { FsService } from '../../core/fs.service';
import { FileContentResponse, FsEntry } from '../../core/models';
import { MonacoEditorComponent } from '../editor/monaco-editor.component';

export interface BreadcrumbSegment {
  label: string;
  path: string;
}

type ModalAction =
  | { kind: 'new-file' }
  | { kind: 'new-folder' }
  | { kind: 'rename'; entry: FsEntry }
  | { kind: 'delete'; entry: FsEntry };

@Component({
  selector: 'app-browser',
  imports: [FormsModule, MonacoEditorComponent],
  templateUrl: './browser.component.html',
})
export class BrowserComponent implements OnInit {
  protected readonly auth = inject(AuthService);
  private readonly fs = inject(FsService);
  private readonly sanitizer = inject(DomSanitizer);
  private readonly searchInput = viewChild<ElementRef<HTMLInputElement>>('searchInput');

  protected readonly currentPath = signal<string>('.');
  protected readonly entries = signal<FsEntry[]>([]);
  protected readonly selectedEntry = signal<FsEntry | null>(null);
  protected readonly loading = signal<boolean>(false);
  protected readonly errorMessage = signal<string | null>(null);
  protected readonly statusMessage = signal<string | null>(null);

  // Search state
  protected searchQuery = '';
  protected readonly activeSearch = signal<string | null>(null);

  // Editor & preview state
  protected readonly fileLoading = signal<boolean>(false);
  protected readonly activeFile = signal<FileContentResponse | null>(null);
  protected readonly editorContent = signal<string>('');
  protected readonly savedContent = signal<string>('');
  protected readonly saving = signal<boolean>(false);
  protected readonly saveNotice = signal<string | null>(null);

  // Upload & modal action state
  protected readonly uploading = signal<boolean>(false);
  protected readonly dragOver = signal<boolean>(false);
  protected readonly modalAction = signal<ModalAction | null>(null);
  protected modalInput = '';
  protected readonly actionBusy = signal<boolean>(false);

  protected readonly isDirty = computed(() => {
    const file = this.activeFile();
    return !!file && file.kind === 'text' && this.editorContent() !== this.savedContent();
  });

  protected readonly breadcrumbs = computed<BreadcrumbSegment[]>(() => {
    const raw = this.currentPath();
    const crumbs: BreadcrumbSegment[] = [{ label: 'root', path: '.' }];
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

  protected readonly pdfSafeUrl = computed<SafeResourceUrl | null>(() => {
    const file = this.activeFile();
    if (!file || file.kind !== 'pdf') {
      return null;
    }
    return this.sanitizer.bypassSecurityTrustResourceUrl(this.fs.rawUrl(file.path));
  });

  ngOnInit(): void {
    void this.loadDirectory('.');
  }

  @HostListener('window:keydown', ['$event'])
  onGlobalKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
      event.preventDefault();
      this.focusSearch();
      return;
    }
    if (event.key === '/' && !this.isTypingTarget(event.target)) {
      event.preventDefault();
      this.focusSearch();
    }
  }

  private focusSearch(): void {
    const el = this.searchInput()?.nativeElement;
    if (el) {
      el.focus();
      el.select();
    }
  }

  private isTypingTarget(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) {
      return false;
    }
    const tag = target.tagName;
    return tag === 'INPUT' || tag === 'TEXTAREA' || target.isContentEditable;
  }

  async loadDirectory(path: string): Promise<void> {
    if (!this.confirmDiscardIfDirty()) {
      return;
    }

    this.loading.set(true);
    this.errorMessage.set(null);
    this.statusMessage.set(null);
    this.activeSearch.set(null);
    this.searchQuery = '';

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

  async runSearch(): Promise<void> {
    const q = this.searchQuery.trim();
    if (!q) {
      await this.clearSearch();
      return;
    }
    if (!this.confirmDiscardIfDirty()) {
      return;
    }

    this.loading.set(true);
    this.errorMessage.set(null);
    this.statusMessage.set(null);

    try {
      const res = await firstValueFrom(this.fs.search(q));
      this.activeSearch.set(res.query);
      this.entries.set(res.entries ?? []);
      this.clearOpenFile();
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Search failed.'));
    } finally {
      this.loading.set(false);
    }
  }

  async clearSearch(): Promise<void> {
    this.searchQuery = '';
    if (this.activeSearch() !== null) {
      await this.loadDirectory(this.currentPath());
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

  closeActiveFile(): void {
    if (!this.confirmDiscardIfDirty()) {
      return;
    }
    this.clearOpenFile();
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

  async onFilesSelected(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const files = input.files ? Array.from(input.files) : [];
    input.value = '';
    await this.uploadFiles(files);
  }

  onDragOver(event: DragEvent): void {
    if (this.auth.readOnly() || this.activeSearch() !== null) {
      return;
    }
    event.preventDefault();
    this.dragOver.set(true);
  }

  onDragLeave(event: DragEvent): void {
    const current = event.currentTarget as HTMLElement | null;
    const related = event.relatedTarget as Node | null;
    if (current && related && current.contains(related)) {
      return;
    }
    this.dragOver.set(false);
  }

  async onDrop(event: DragEvent): Promise<void> {
    event.preventDefault();
    this.dragOver.set(false);
    if (this.auth.readOnly() || this.activeSearch() !== null) {
      return;
    }
    const files = event.dataTransfer?.files ? Array.from(event.dataTransfer.files) : [];
    await this.uploadFiles(files);
  }

  private async uploadFiles(files: File[]): Promise<void> {
    if (files.length === 0 || this.auth.readOnly() || this.uploading()) {
      return;
    }

    this.uploading.set(true);
    this.errorMessage.set(null);
    this.statusMessage.set(null);

    try {
      const res = await firstValueFrom(this.fs.upload(this.currentPath(), files));
      this.statusMessage.set(`Uploaded ${res.uploaded.length} file(s).`);
      await this.reloadCurrentView();
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'File upload failed.'));
    } finally {
      this.uploading.set(false);
    }
  }

  openCreateModal(isDir: boolean): void {
    this.modalInput = '';
    this.modalAction.set({ kind: isDir ? 'new-folder' : 'new-file' });
  }

  openRenameModal(entry: FsEntry, event: Event): void {
    event.stopPropagation();
    this.modalInput = entry.name;
    this.modalAction.set({ kind: 'rename', entry });
  }

  openDeleteModal(entry: FsEntry, event: Event): void {
    event.stopPropagation();
    this.modalAction.set({ kind: 'delete', entry });
  }

  closeModal(): void {
    if (this.actionBusy()) {
      return;
    }
    this.modalAction.set(null);
    this.modalInput = '';
  }

  async confirmModalAction(): Promise<void> {
    const action = this.modalAction();
    if (!action || this.actionBusy()) {
      return;
    }

    this.actionBusy.set(true);
    this.errorMessage.set(null);
    this.statusMessage.set(null);

    try {
      if (action.kind === 'new-file' || action.kind === 'new-folder') {
        const name = this.modalInput.trim();
        if (!name || name.includes('/') || name.includes('\\')) {
          this.errorMessage.set('Enter a valid name without path separators.');
          return;
        }
        const target = this.joinInCurrentDir(name);
        const res = await firstValueFrom(this.fs.create(target, action.kind === 'new-folder'));
        this.modalAction.set(null);
        await this.reloadCurrentView();
        if (!res.entry.isDir) {
          await this.openFile(res.entry);
        }
      } else if (action.kind === 'rename') {
        const nextName = this.modalInput.trim();
        if (!nextName || nextName.includes('/') || nextName.includes('\\')) {
          this.errorMessage.set('Enter a valid name without path separators.');
          return;
        }
        const parent = this.parentDirOf(action.entry.path);
        const newPath = parent === '.' ? nextName : `${parent}/${nextName}`;
        await firstValueFrom(this.fs.rename(action.entry.path, newPath));
        if (this.selectedEntry()?.path === action.entry.path) {
          this.clearOpenFile();
        }
        this.modalAction.set(null);
        await this.reloadCurrentView();
      } else if (action.kind === 'delete') {
        await firstValueFrom(this.fs.delete(action.entry.path));
        if (this.selectedEntry()?.path === action.entry.path) {
          this.clearOpenFile();
        }
        this.modalAction.set(null);
        this.statusMessage.set(`Deleted "${action.entry.name}".`);
        await this.reloadCurrentView();
      }
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Operation failed.'));
    } finally {
      this.actionBusy.set(false);
    }
  }

  fileBadgeKind(entry: FsEntry): 'dir' | 'image' | 'pdf' | 'code' | 'file' {
    if (entry.isDir) {
      return 'dir';
    }
    const lower = entry.name.toLowerCase();
    const dot = lower.lastIndexOf('.');
    const ext = dot >= 0 ? lower.slice(dot) : '';
    if (['.png', '.jpg', '.jpeg', '.gif', '.webp', '.bmp', '.ico', '.avif', '.svg'].includes(ext)) {
      return 'image';
    }
    if (ext === '.pdf') {
      return 'pdf';
    }
    if (
      [
        '.go',
        '.ts',
        '.tsx',
        '.js',
        '.jsx',
        '.py',
        '.sh',
        '.json',
        '.yaml',
        '.yml',
        '.md',
        '.html',
        '.css',
        '.sql',
        '.toml',
        '.ini',
        '.conf',
        '.env',
      ].includes(ext) ||
      lower === 'dockerfile' ||
      lower === 'makefile'
    ) {
      return 'code';
    }
    return 'file';
  }

  downloadUrl(path: string): string {
    return this.fs.downloadUrl(path);
  }

  rawUrl(path: string): string {
    return this.fs.rawUrl(path);
  }

  goUp(): void {
    const path = this.currentPath();
    if (!path || path === '.') {
      return;
    }
    void this.loadDirectory(this.parentDirOf(path));
  }

  refresh(): void {
    void this.reloadCurrentView();
  }

  dismissError(): void {
    this.errorMessage.set(null);
  }

  dismissStatus(): void {
    this.statusMessage.set(null);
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

  private async reloadCurrentView(): Promise<void> {
    const q = this.activeSearch();
    if (q !== null) {
      const res = await firstValueFrom(this.fs.search(q));
      this.entries.set(res.entries ?? []);
      return;
    }
    const res = await firstValueFrom(this.fs.list(this.currentPath()));
    this.currentPath.set(res.path || '.');
    this.entries.set(res.entries ?? []);
  }

  private joinInCurrentDir(name: string): string {
    const dir = this.currentPath();
    return !dir || dir === '.' ? name : `${dir}/${name}`;
  }

  private parentDirOf(relPath: string): string {
    const idx = relPath.lastIndexOf('/');
    return idx === -1 ? '.' : relPath.slice(0, idx);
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
