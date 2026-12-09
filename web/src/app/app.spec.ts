import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { App } from './app';
import { AuthService } from './core/auth.service';
import { MonacoLoaderService } from './core/monaco-loader.service';

describe('App', () => {
  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [App],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        {
          provide: MonacoLoaderService,
          useValue: { load: () => new Promise(() => {}) },
        },
      ],
    }).compileComponents();
  });

  it('should render login screen when session is unauthenticated', async () => {
    const httpTesting = TestBed.inject(HttpTestingController);
    const fixture = TestBed.createComponent(App);
    fixture.detectChanges();

    const req = httpTesting.expectOne('/api/auth/session');
    req.flush({ authenticated: false, readOnly: false });
    await fixture.whenStable();
    fixture.detectChanges();

    const el = fixture.nativeElement as HTMLElement;
    expect(el.textContent).toContain('Sign in');
    httpTesting.verify();
  });

  it('should render file browser when authenticated', async () => {
    const httpTesting = TestBed.inject(HttpTestingController);
    const auth = TestBed.inject(AuthService);
    auth.status.set('authenticated');
    auth.csrfToken.set('test-csrf');

    const fixture = TestBed.createComponent(App);
    fixture.detectChanges();

    const sessionReq = httpTesting.expectOne('/api/auth/session');
    sessionReq.flush({ authenticated: true, csrfToken: 'test-csrf', readOnly: true });

    const listReq = httpTesting.expectOne('/api/fs/list');
    listReq.flush({
      path: '.',
      readOnly: true,
      entries: [
        { name: 'docs', path: 'docs', isDir: true, size: 0, modTime: '2026-12-09T10:00:00Z' },
        { name: 'README.md', path: 'README.md', isDir: false, size: 512, modTime: '2026-12-09T10:00:00Z' },
      ],
    });

    await fixture.whenStable();
    fixture.detectChanges();

    const el = fixture.nativeElement as HTMLElement;
    expect(el.textContent).toContain('Read-only');
    expect(el.textContent).toContain('docs');
    expect(el.textContent).toContain('README.md');
    httpTesting.verify();
  });

  it('should load text file content when selected in the browser', async () => {
    const httpTesting = TestBed.inject(HttpTestingController);
    const auth = TestBed.inject(AuthService);
    auth.status.set('authenticated');

    const fixture = TestBed.createComponent(App);
    fixture.detectChanges();

    httpTesting
      .expectOne('/api/auth/session')
      .flush({ authenticated: true, csrfToken: 'tok', readOnly: false });
    httpTesting.expectOne('/api/fs/list').flush({
      path: '.',
      readOnly: false,
      entries: [
        { name: 'Dockerfile', path: 'Dockerfile', isDir: false, size: 17, modTime: '2026-12-09T10:00:00Z' },
      ],
    });

    await fixture.whenStable();
    fixture.detectChanges();

    const row = (fixture.nativeElement as HTMLElement).querySelector('aside ul li') as HTMLElement;
    row.click();
    fixture.detectChanges();

    const fileReq = httpTesting.expectOne('/api/fs/file?path=Dockerfile');
    fileReq.flush({
      path: 'Dockerfile',
      name: 'Dockerfile',
      size: 17,
      modTime: '2026-12-09T10:00:00Z',
      kind: 'text',
      language: 'dockerfile',
      mimeType: 'text/plain; charset=utf-8',
      editable: true,
      content: 'FROM alpine:3.20\n',
    });

    await fixture.whenStable();
    fixture.detectChanges();

    const el = fixture.nativeElement as HTMLElement;
    expect(el.textContent).toContain('dockerfile');
    expect(el.textContent).toContain('Save');
    httpTesting.verify();
  });

  it('should require confirmation before deleting a file', async () => {
    const httpTesting = TestBed.inject(HttpTestingController);
    const auth = TestBed.inject(AuthService);
    auth.status.set('authenticated');

    const fixture = TestBed.createComponent(App);
    fixture.detectChanges();

    httpTesting
      .expectOne('/api/auth/session')
      .flush({ authenticated: true, csrfToken: 'tok', readOnly: false });
    httpTesting.expectOne('/api/fs/list').flush({
      path: '.',
      readOnly: false,
      entries: [
        { name: 'old.txt', path: 'old.txt', isDir: false, size: 4, modTime: '2026-12-09T10:00:00Z' },
      ],
    });

    await fixture.whenStable();
    fixture.detectChanges();

    const buttons = Array.from((fixture.nativeElement as HTMLElement).querySelectorAll('button'));
    const deleteRowBtn = buttons.find((b) => b.getAttribute('aria-label') === 'Delete');
    expect(deleteRowBtn).toBeTruthy();
    deleteRowBtn!.click();
    fixture.detectChanges();

    // No DELETE request sent yet until confirmation modal button is clicked.
    httpTesting.expectNone('/api/fs/delete?path=old.txt');
    expect((fixture.nativeElement as HTMLElement).textContent).toContain('Confirm deletion');

    const confirmBtn = Array.from(
      (fixture.nativeElement as HTMLElement).querySelectorAll('button'),
    ).find((b) => b.textContent?.trim() === 'Delete');
    expect(confirmBtn).toBeTruthy();
    confirmBtn!.click();
    fixture.detectChanges();

    const delReq = httpTesting.expectOne('/api/fs/delete?path=old.txt');
    expect(delReq.request.method).toBe('DELETE');
    delReq.flush({ deleted: 'old.txt' });

    await fixture.whenStable();
    httpTesting.expectOne('/api/fs/list').flush({ path: '.', readOnly: false, entries: [] });
    httpTesting.verify();
  });

  it('should expand folder tree inline and keep multiple open file tabs', async () => {
    const httpTesting = TestBed.inject(HttpTestingController);
    const auth = TestBed.inject(AuthService);
    auth.status.set('authenticated');

    const fixture = TestBed.createComponent(App);
    fixture.detectChanges();

    httpTesting
      .expectOne('/api/auth/session')
      .flush({ authenticated: true, csrfToken: 'tok', readOnly: false });
    httpTesting.expectOne('/api/fs/list').flush({
      path: '.',
      readOnly: false,
      entries: [
        { name: 'docs', path: 'docs', isDir: true, size: 0, modTime: '2026-12-09T10:00:00Z' },
        { name: 'Dockerfile', path: 'Dockerfile', isDir: false, size: 17, modTime: '2026-12-09T10:00:00Z' },
      ],
    });

    await fixture.whenStable();
    fixture.detectChanges();

    // Expand 'docs' folder inline.
    const rows = (fixture.nativeElement as HTMLElement).querySelectorAll('aside ul li');
    (rows[0] as HTMLElement).click();
    fixture.detectChanges();

    httpTesting.expectOne('/api/fs/list?path=docs').flush({
      path: 'docs',
      readOnly: false,
      entries: [
        { name: 'guide.md', path: 'docs/guide.md', isDir: false, size: 22, modTime: '2026-12-09T10:00:00Z' },
      ],
    });

    await fixture.whenStable();
    fixture.detectChanges();

    const treeItems = (fixture.nativeElement as HTMLElement).querySelectorAll('aside ul li');
    expect(treeItems.length).toBe(3);
    expect(treeItems[1].textContent).toContain('guide.md');

    // Open both guide.md and Dockerfile into separate tabs.
    (treeItems[1] as HTMLElement).click();
    (treeItems[2] as HTMLElement).click();
    fixture.detectChanges();

    httpTesting.expectOne('/api/fs/file?path=docs/guide.md').flush({
      path: 'docs/guide.md',
      name: 'guide.md',
      size: 22,
      modTime: '2026-12-09T10:00:00Z',
      kind: 'text',
      language: 'markdown',
      mimeType: 'text/plain; charset=utf-8',
      editable: true,
      content: '# Guide\n',
    });
    httpTesting.expectOne('/api/fs/file?path=Dockerfile').flush({
      path: 'Dockerfile',
      name: 'Dockerfile',
      size: 17,
      modTime: '2026-12-09T10:00:00Z',
      kind: 'text',
      language: 'dockerfile',
      mimeType: 'text/plain; charset=utf-8',
      editable: true,
      content: 'FROM alpine:3.20\n',
    });

    await fixture.whenStable();
    fixture.detectChanges();

    const tabs = (fixture.nativeElement as HTMLElement).querySelectorAll('[role="tab"]');
    expect(tabs.length).toBe(2);
    expect(tabs[0].textContent).toContain('guide.md');
    expect(tabs[1].textContent).toContain('Dockerfile');
    httpTesting.verify();
  });
});
