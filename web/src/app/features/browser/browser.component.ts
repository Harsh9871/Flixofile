import { HttpErrorResponse } from '@angular/common/http';
import { Component, computed, inject, OnInit, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { FsService } from '../../core/fs.service';
import { FsEntry } from '../../core/models';

export interface BreadcrumbSegment {
  label: string;
  path: string;
}

@Component({
  selector: 'app-browser',
  imports: [],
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
    this.loading.set(true);
    this.errorMessage.set(null);

    try {
      const res = await firstValueFrom(this.fs.list(path));
      this.currentPath.set(res.path || '.');
      this.entries.set(res.entries ?? []);
      this.selectedEntry.set(null);
    } catch (err: unknown) {
      this.errorMessage.set(this.describeError(err));
    } finally {
      this.loading.set(false);
    }
  }

  openEntry(entry: FsEntry): void {
    if (entry.isDir) {
      void this.loadDirectory(entry.path);
      return;
    }
    this.selectedEntry.set(entry);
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

  private describeError(err: unknown): string {
    if (err instanceof HttpErrorResponse && typeof err.error?.error === 'string') {
      return err.error.error;
    }
    return 'Failed to load directory contents.';
  }
}
