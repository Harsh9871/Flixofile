import {
  Component,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  input,
  OnInit,
  output,
  signal,
  viewChild,
} from '@angular/core';
import type * as Monaco from 'monaco-editor';
import { MonacoLoaderService } from '../../core/monaco-loader.service';

@Component({
  selector: 'app-monaco-editor',
  host: { class: 'block h-full w-full' },
  template: `
    <div class="relative h-full w-full bg-[#0B0D12]">
      @if (loading()) {
        <div class="flex h-full items-center justify-center gap-2 text-xs text-zinc-400">
          <span class="h-2 w-2 animate-pulse rounded-full bg-cyan-400"></span>
          <span>Loading editor...</span>
        </div>
      } @else if (loadError()) {
        <div class="flex h-full items-center justify-center p-6 text-xs text-rose-400">
          {{ loadError() }}
        </div>
      }
      <div #editorHost class="h-full w-full" [class.hidden]="loading() || !!loadError()"></div>
    </div>
  `,
})
export class MonacoEditorComponent implements OnInit {
  private readonly loader = inject(MonacoLoaderService);
  private readonly destroyRef = inject(DestroyRef);

  readonly path = input<string>('');
  readonly openPaths = input<string[]>([]);
  readonly value = input<string>('');
  readonly language = input<string>('plaintext');
  readonly readOnly = input<boolean>(false);

  readonly valueChange = output<string>();
  readonly saveRequested = output<void>();

  protected readonly loading = signal(true);
  protected readonly loadError = signal<string | null>(null);

  private readonly editorHost = viewChild.required<ElementRef<HTMLDivElement>>('editorHost');
  private monacoApi: typeof Monaco | null = null;
  private editor: Monaco.editor.IStandaloneCodeEditor | null = null;
  private readonly models = new Map<string, Monaco.editor.ITextModel>();
  private applyingExternalUpdate = false;

  constructor() {
    effect(() => {
      const activePath = this.path();
      const nextValue = this.value();
      const nextLang = this.language() || 'plaintext';
      const nextReadOnly = this.readOnly();
      const keptPaths = new Set(this.openPaths());

      if (!this.editor || !this.monacoApi) {
        return;
      }

      // Dispose models for closed tabs.
      for (const [modelPath, model] of this.models.entries()) {
        if (!keptPaths.has(modelPath) && modelPath !== activePath) {
          model.dispose();
          this.models.delete(modelPath);
        }
      }

      const model = this.getOrCreateModel(activePath, nextValue, nextLang);
      if (this.editor.getModel() !== model) {
        this.applyingExternalUpdate = true;
        this.editor.setModel(model);
        this.applyingExternalUpdate = false;
      } else if (model.getValue() !== nextValue) {
        this.applyingExternalUpdate = true;
        model.setValue(nextValue);
        this.applyingExternalUpdate = false;
      }

      this.monacoApi.editor.setModelLanguage(model, nextLang);
      this.editor.updateOptions({ readOnly: nextReadOnly });
    });

    this.destroyRef.onDestroy(() => {
      this.editor?.dispose();
      this.editor = null;
      for (const model of this.models.values()) {
        model.dispose();
      }
      this.models.clear();
    });
  }

  ngOnInit(): void {
    void this.initEditor();
  }

  private getOrCreateModel(
    filePath: string,
    initialValue: string,
    lang: string,
  ): Monaco.editor.ITextModel {
    const key = filePath || '__untitled__';
    const existing = this.models.get(key);
    if (existing && !existing.isDisposed()) {
      return existing;
    }
    const created = this.monacoApi!.editor.createModel(initialValue, lang);
    this.models.set(key, created);
    return created;
  }

  private async initEditor(): Promise<void> {
    try {
      const monaco = await this.loader.load();
      this.monacoApi = monaco;

      monaco.editor.defineTheme('flixo-dark', {
        base: 'vs-dark',
        inherit: true,
        rules: [],
        colors: {
          'editor.background': '#0B0D12',
          'editorGutter.background': '#0B0D12',
          'editorLineNumber.foreground': '#4B5568',
          'editorLineNumber.activeForeground': '#9CA3AF',
          'editor.lineHighlightBackground': '#131722',
          'editor.selectionBackground': '#1E3A5F80',
        },
      });

      const hostEl = this.editorHost().nativeElement;
      const initialModel = this.getOrCreateModel(
        this.path(),
        this.value(),
        this.language() || 'plaintext',
      );
      this.editor = monaco.editor.create(hostEl, {
        model: initialModel,
        theme: 'flixo-dark',
        readOnly: this.readOnly(),
        automaticLayout: true,
        minimap: { enabled: false },
        fontSize: 13,
        lineHeight: 21,
        padding: { top: 14, bottom: 14 },
        lineNumbers: 'on',
        scrollBeyondLastLine: false,
        wordWrap: 'on',
        tabSize: 2,
        renderLineHighlight: 'gutter',
        smoothScrolling: true,
      });

      this.editor.onDidChangeModelContent(() => {
        if (this.applyingExternalUpdate || !this.editor) {
          return;
        }
        this.valueChange.emit(this.editor.getValue());
      });

      this.editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => {
        if (!this.readOnly()) {
          this.saveRequested.emit();
        }
      });

      this.loading.set(false);
    } catch (err: unknown) {
      this.loading.set(false);
      this.loadError.set(err instanceof Error ? err.message : 'Failed to load Monaco Editor');
    }
  }
}
