import { HttpErrorResponse } from '@angular/common/http';
import {
  Component,
  computed,
  ElementRef,
  HostListener,
  inject,
  OnInit,
  signal,
  viewChild,
} from '@angular/core';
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

export interface TreeNode {
  entry: FsEntry;
  depth: number;
  expanded: boolean;
  loading: boolean;
}

export interface OpenFileTab {
  entry: FsEntry;
  file: FileContentResponse | null;
  loading: boolean;
  error: string | null;
  savedContent: string;
  editorContent: string;
  saving: boolean;
  saveNotice: string | null;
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

  // Explorer tree state
  protected readonly targetDir = signal<string>('.');
  protected readonly childrenByDir = signal<Record<string, FsEntry[]>>({});
  protected readonly expandedDirs = signal<Set<string>>(new Set());
  protected readonly loadingDirs = signal<Set<string>>(new Set());
  protected readonly rootLoading = signal<boolean>(false);

  // Search state
  protected searchQuery = '';
  protected readonly activeSearch = signal<string | null>(null);
  protected readonly searchResults = signal<FsEntry[]>([]);
  protected readonly searchLoading = signal<boolean>(false);

  // Multi-tab editor & preview state
  protected readonly openTabs = signal<OpenFileTab[]>([]);
  protected readonly activeTabPath = signal<string | null>(null);

  // Alerts, upload & modal state
  protected readonly errorMessage = signal<string | null>(null);
  protected readonly statusMessage = signal<string | null>(null);
  protected readonly uploading = signal<boolean>(false);
  protected readonly dragOver = signal<boolean>(false);
  protected readonly modalAction = signal<ModalAction | null>(null);
  protected modalInput = '';
  protected readonly actionBusy = signal<boolean>(false);

  protected readonly visibleNodes = computed<TreeNode[]>(() => {
    if (this.activeSearch() !== null) {
      return this.searchResults().map((entry) => ({
        entry,
        depth: 0,
        expanded: false,
        loading: false,
      }));
    }

    const byDir = this.childrenByDir();
    const expanded = this.expandedDirs();
    const loading = this.loadingDirs();
    const nodes: TreeNode[] = [];

    const walk = (dirPath: string, depth: number) => {
      const items = byDir[dirPath] ?? [];
      for (const entry of items) {
        const isExpanded = entry.isDir && expanded.has(entry.path);
        nodes.push({
          entry,
          depth,
          expanded: isExpanded,
          loading: entry.isDir && loading.has(entry.path),
        });
        if (isExpanded) {
          walk(entry.path, depth + 1);
        }
      }
    };

    walk('.', 0);
    return nodes;
  });

  protected readonly itemCount = computed(() =>
    this.activeSearch() !== null
      ? this.searchResults().length
      : (this.childrenByDir()['.']?.length ?? 0),
  );

  protected readonly hasExpandedDirs = computed(() => this.expandedDirs().size > 0);

  protected readonly activeTab = computed<OpenFileTab | null>(() => {
    const activePath = this.activeTabPath();
    if (!activePath) {
      return null;
    }
    return this.openTabs().find((t) => t.entry.path === activePath) ?? null;
  });

  protected readonly openTabPaths = computed(() => this.openTabs().map((t) => t.entry.path));

  protected readonly activeTabDirty = computed(() => {
    const tab = this.activeTab();
    return !!tab && this.isTabDirty(tab);
  });

  protected readonly breadcrumbs = computed<BreadcrumbSegment[]>(() => {
    const raw = this.targetDir();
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

  protected readonly pdfSafeUrl = computed<SafeResourceUrl | null>(() => {
    const tab = this.activeTab();
    if (!tab?.file || tab.file.kind !== 'pdf') {
      return null;
    }
    return this.sanitizer.bypassSecurityTrustResourceUrl(this.fs.rawUrl(tab.file.path));
  });

  ngOnInit(): void {
    void this.loadDirectory('.', true);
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

  async loadDirectory(path: string, resetSearch = false): Promise<void> {
    const normalized = path || '.';
    if (resetSearch) {
      this.activeSearch.set(null);
      this.searchQuery = '';
    }

    if (normalized === '.') {
      this.rootLoading.set(true);
    } else {
      this.setDirLoading(normalized, true);
    }
    this.errorMessage.set(null);

    try {
      const res = await firstValueFrom(this.fs.list(normalized));
      const resolvedPath = res.path || '.';
      this.childrenByDir.update((prev) => ({
        ...prev,
        [resolvedPath]: res.entries ?? [],
      }));
      this.targetDir.set(resolvedPath);
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Failed to load directory contents.'));
    } finally {
      if (normalized === '.') {
        this.rootLoading.set(false);
      } else {
        this.setDirLoading(normalized, false);
      }
    }
  }

  async toggleFolder(entry: FsEntry): Promise<void> {
    this.targetDir.set(entry.path);
    const expanded = this.expandedDirs();

    if (expanded.has(entry.path)) {
      const next = new Set(expanded);
      next.delete(entry.path);
      this.expandedDirs.set(next);
      return;
    }

    const next = new Set(expanded);
    next.add(entry.path);
    this.expandedDirs.set(next);

    if (!this.childrenByDir()[entry.path]) {
      await this.loadDirectory(entry.path);
    }
  }

  collapseAll(): void {
    this.expandedDirs.set(new Set());
    this.targetDir.set('.');
  }

  async runSearch(): Promise<void> {
    const q = this.searchQuery.trim();
    if (!q) {
      await this.clearSearch();
      return;
    }

    this.searchLoading.set(true);
    this.errorMessage.set(null);

    try {
      const res = await firstValueFrom(this.fs.search(q));
      this.activeSearch.set(res.query);
      this.searchResults.set(res.entries ?? []);
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Search failed.'));
    } finally {
      this.searchLoading.set(false);
    }
  }

  async clearSearch(): Promise<void> {
    this.searchQuery = '';
    if (this.activeSearch() !== null) {
      this.activeSearch.set(null);
      this.searchResults.set([]);
    }
  }

  async openEntry(entry: FsEntry): Promise<void> {
    if (entry.isDir) {
      if (this.activeSearch() !== null) {
        await this.revealDirectoryFromSearch(entry.path);
        return;
      }
      await this.toggleFolder(entry);
      return;
    }

    this.targetDir.set(this.parentDirOf(entry.path));
    await this.openFile(entry);
  }

  private async revealDirectoryFromSearch(dirPath: string): Promise<void> {
    await this.clearSearch();
    const parts = dirPath.split('/').filter(Boolean);
    let acc = '';
    const nextExpanded = new Set(this.expandedDirs());
    for (const part of parts) {
      acc = acc ? `${acc}/${part}` : part;
      nextExpanded.add(acc);
      if (!this.childrenByDir()[acc]) {
        await this.loadDirectory(acc);
      }
    }
    this.expandedDirs.set(nextExpanded);
    this.targetDir.set(dirPath);
  }

  async openFile(entry: FsEntry): Promise<void> {
    const existing = this.openTabs().find((t) => t.entry.path === entry.path);
    if (existing) {
      this.activeTabPath.set(entry.path);
      return;
    }

    const newTab: OpenFileTab = {
      entry,
      file: null,
      loading: true,
      error: null,
      savedContent: '',
      editorContent: '',
      saving: false,
      saveNotice: null,
    };

    this.openTabs.update((tabs) => [...tabs, newTab]);
    this.activeTabPath.set(entry.path);

    try {
      const file = await firstValueFrom(this.fs.getFile(entry.path));
      const initial = file.content ?? '';
      this.updateTab(entry.path, (tab) => ({
        ...tab,
        file,
        loading: false,
        savedContent: initial,
        editorContent: initial,
      }));
    } catch (err: unknown) {
      const msg = this.describeError(err, 'Failed to open file.');
      this.updateTab(entry.path, (tab) => ({
        ...tab,
        loading: false,
        error: msg,
      }));
    }
  }

  selectTab(path: string): void {
    this.activeTabPath.set(path);
  }

  closeTab(path: string, event?: Event): void {
    event?.stopPropagation();
    const tab = this.openTabs().find((t) => t.entry.path === path);
    if (!tab) {
      return;
    }
    if (this.isTabDirty(tab)) {
      if (!window.confirm(`Discard unsaved changes in "${tab.entry.name}"?`)) {
        return;
      }
    }

    const tabs = this.openTabs();
    const idx = tabs.findIndex((t) => t.entry.path === path);
    const remaining = tabs.filter((t) => t.entry.path !== path);
    this.openTabs.set(remaining);

    if (this.activeTabPath() === path) {
      if (remaining.length === 0) {
        this.activeTabPath.set(null);
      } else {
        const nextIdx = Math.min(idx, remaining.length - 1);
        this.activeTabPath.set(remaining[nextIdx].entry.path);
      }
    }
  }

  isTabDirty(tab: OpenFileTab): boolean {
    return !!tab.file && tab.file.kind === 'text' && tab.editorContent !== tab.savedContent;
  }

  onEditorChange(nextValue: string): void {
    const path = this.activeTabPath();
    if (!path) {
      return;
    }
    this.updateTab(path, (tab) => ({
      ...tab,
      editorContent: nextValue,
      saveNotice: null,
    }));
  }

  discardChanges(): void {
    const path = this.activeTabPath();
    if (!path) {
      return;
    }
    this.updateTab(path, (tab) => ({
      ...tab,
      editorContent: tab.savedContent,
      saveNotice: null,
    }));
  }

  async saveActiveFile(): Promise<void> {
    const tab = this.activeTab();
    if (!tab?.file || tab.file.kind !== 'text' || !tab.file.editable || tab.saving) {
      return;
    }

    const path = tab.entry.path;
    const contentToSave = tab.editorContent;
    this.updateTab(path, (t) => ({ ...t, saving: true, saveNotice: null }));
    this.errorMessage.set(null);

    try {
      const res = await firstValueFrom(this.fs.saveFile(path, contentToSave));
      this.updateTab(path, (t) => ({
        ...t,
        saving: false,
        savedContent: contentToSave,
        saveNotice: 'Saved',
        entry: res.entry,
        file: t.file
          ? {
              ...t.file,
              size: res.entry.size,
              modTime: res.entry.modTime,
              content: contentToSave,
            }
          : null,
      }));
      this.replaceEntryInTree(res.entry);
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Failed to save file.'));
      this.updateTab(path, (t) => ({ ...t, saving: false }));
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

    const destDir = this.targetDir();
    this.uploading.set(true);
    this.errorMessage.set(null);
    this.statusMessage.set(null);

    try {
      const res = await firstValueFrom(this.fs.upload(destDir, files));
      this.statusMessage.set(`Uploaded ${res.uploaded.length} file(s) to ${destDir}.`);
      await this.reloadDirectory(destDir);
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
        const dir = this.targetDir();
        const target = dir === '.' ? name : `${dir}/${name}`;
        const res = await firstValueFrom(this.fs.create(target, action.kind === 'new-folder'));
        this.modalAction.set(null);
        await this.reloadDirectory(dir);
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
        const res = await firstValueFrom(this.fs.rename(action.entry.path, newPath));
        this.handleRenamedInTabsAndTree(action.entry, res.entry);
        this.modalAction.set(null);
        await this.reloadAfterTreeMutation(parent);
      } else if (action.kind === 'delete') {
        await firstValueFrom(this.fs.delete(action.entry.path));
        this.handleDeletedInTabsAndTree(action.entry);
        this.modalAction.set(null);
        this.statusMessage.set(`Deleted "${action.entry.name}".`);
        await this.reloadAfterTreeMutation(this.parentDirOf(action.entry.path));
      }
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err, 'Operation failed.'));
    } finally {
      this.actionBusy.set(false);
    }
  }

  async refresh(): Promise<void> {
    const q = this.activeSearch();
    if (q !== null) {
      await this.runSearch();
      return;
    }

    const prevTarget = this.targetDir();
    const dirsToRefresh = ['.', ...Array.from(this.expandedDirs())];
    for (const dir of dirsToRefresh) {
      await this.reloadDirectory(dir);
    }
    this.targetDir.set(prevTarget);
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

  private async reloadAfterTreeMutation(parentDir: string): Promise<void> {
    const q = this.activeSearch();
    if (q !== null) {
      const res = await firstValueFrom(this.fs.search(q));
      this.searchResults.set(res.entries ?? []);
      return;
    }
    await this.reloadDirectory(parentDir);
  }

  private async reloadDirectory(dir: string): Promise<void> {
    const res = await firstValueFrom(this.fs.list(dir));
    const resolved = res.path || '.';
    this.childrenByDir.update((prev) => ({
      ...prev,
      [resolved]: res.entries ?? [],
    }));
    if (resolved !== '.') {
      const next = new Set(this.expandedDirs());
      next.add(resolved);
      this.expandedDirs.set(next);
    }
  }

  private setDirLoading(dir: string, isLoading: boolean): void {
    this.loadingDirs.update((prev) => {
      const next = new Set(prev);
      if (isLoading) {
        next.add(dir);
      } else {
        next.delete(dir);
      }
      return next;
    });
  }

  private updateTab(path: string, updater: (tab: OpenFileTab) => OpenFileTab): void {
    this.openTabs.update((tabs) => tabs.map((t) => (t.entry.path === path ? updater(t) : t)));
  }

  private replaceEntryInTree(updated: FsEntry): void {
    const parent = this.parentDirOf(updated.path);
    this.childrenByDir.update((prev) => {
      const list = prev[parent];
      if (!list) {
        return prev;
      }
      return {
        ...prev,
        [parent]: list.map((item) => (item.path === updated.path ? updated : item)),
      };
    });
  }

  private handleRenamedInTabsAndTree(oldEntry: FsEntry, newEntry: FsEntry): void {
    const oldPath = oldEntry.path;
    const newPath = newEntry.path;

    if (!oldEntry.isDir) {
      this.openTabs.update((tabs) =>
        tabs.map((tab) =>
          tab.entry.path === oldPath
            ? {
                ...tab,
                entry: newEntry,
                file: tab.file ? { ...tab.file, path: newPath, name: newEntry.name } : null,
              }
            : tab,
        ),
      );
      if (this.activeTabPath() === oldPath) {
        this.activeTabPath.set(newPath);
      }
      return;
    }

    // Close/prune cached subtrees and tabs under renamed directory.
    const prefix = oldPath + '/';
    this.closeTabsByPrefix(oldPath, prefix);
    this.pruneDirCaches(oldPath, prefix);
    if (this.targetDir() === oldPath || this.targetDir().startsWith(prefix)) {
      this.targetDir.set(newPath);
    }
  }

  private handleDeletedInTabsAndTree(entry: FsEntry): void {
    const prefix = entry.path + '/';
    this.closeTabsByPrefix(entry.path, prefix);
    if (entry.isDir) {
      this.pruneDirCaches(entry.path, prefix);
      if (this.targetDir() === entry.path || this.targetDir().startsWith(prefix)) {
        this.targetDir.set(this.parentDirOf(entry.path));
      }
    }
  }

  private closeTabsByPrefix(exactPath: string, prefix: string): void {
    const remaining = this.openTabs().filter(
      (t) => t.entry.path !== exactPath && !t.entry.path.startsWith(prefix),
    );
    this.openTabs.set(remaining);
    const active = this.activeTabPath();
    if (active && (active === exactPath || active.startsWith(prefix))) {
      this.activeTabPath.set(remaining.length > 0 ? remaining[0].entry.path : null);
    }
  }

  private pruneDirCaches(exactPath: string, prefix: string): void {
    this.expandedDirs.update((prev) => {
      const next = new Set<string>();
      for (const p of prev) {
        if (p !== exactPath && !p.startsWith(prefix)) {
          next.add(p);
        }
      }
      return next;
    });
    this.childrenByDir.update((prev) => {
      const next: Record<string, FsEntry[]> = {};
      for (const [k, v] of Object.entries(prev)) {
        if (k !== exactPath && !k.startsWith(prefix)) {
          next[k] = v;
        }
      }
      return next;
    });
  }

  private parentDirOf(relPath: string): string {
    const idx = relPath.lastIndexOf('/');
    return idx === -1 ? '.' : relPath.slice(0, idx);
  }

  private describeError(err: unknown, fallback: string): string {
    if (err instanceof HttpErrorResponse && typeof err.error?.error === 'string') {
      return err.error.error;
    }
    return fallback;
  }
}
