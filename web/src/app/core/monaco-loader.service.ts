import { Injectable } from '@angular/core';
import type * as Monaco from 'monaco-editor';

type AmdRequire = {
  (deps: string[], onLoad: () => void, onError?: (err: unknown) => void): void;
  config: (cfg: { paths: Record<string, string> }) => void;
};

declare global {
  interface Window {
    monaco?: typeof Monaco;
    require?: AmdRequire;
  }
}

@Injectable({ providedIn: 'root' })
export class MonacoLoaderService {
  private loadPromise: Promise<typeof Monaco> | null = null;

  load(): Promise<typeof Monaco> {
    if (typeof window === 'undefined') {
      return Promise.reject(new Error('Monaco Editor requires a browser environment'));
    }
    if (window.monaco) {
      return Promise.resolve(window.monaco);
    }
    if (this.loadPromise) {
      return this.loadPromise;
    }

    this.loadPromise = new Promise<typeof Monaco>((resolve, reject) => {
      this.ensureStylesheet('/assets/monaco/vs/editor/editor.main.css');

      const onAmdReady = () => {
        const amdRequire = window.require;
        if (!amdRequire) {
          reject(new Error('Monaco AMD loader failed to initialize'));
          return;
        }
        amdRequire.config({ paths: { vs: '/assets/monaco/vs' } });
        amdRequire(
          ['vs/editor/editor.main'],
          () => {
            if (window.monaco) {
              resolve(window.monaco);
            } else {
              reject(new Error('Monaco global object unavailable after script load'));
            }
          },
          (err) => reject(err),
        );
      };

      if (window.require) {
        onAmdReady();
        return;
      }

      const script = document.createElement('script');
      script.src = '/assets/monaco/vs/loader.js';
      script.async = true;
      script.onload = onAmdReady;
      script.onerror = () => reject(new Error('Failed to load Monaco loader script'));
      document.head.appendChild(script);
    }).catch((err) => {
      this.loadPromise = null;
      throw err;
    });

    return this.loadPromise;
  }

  private ensureStylesheet(href: string): void {
    const existing = document.querySelector(`link[href="${href}"]`);
    if (existing) {
      return;
    }
    const link = document.createElement('link');
    link.rel = 'stylesheet';
    link.href = href;
    document.head.appendChild(link);
  }
}
