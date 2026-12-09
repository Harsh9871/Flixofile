import { HttpErrorResponse } from '@angular/common/http';
import { Component, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { AuthService } from '../../core/auth.service';

@Component({
  selector: 'app-login',
  imports: [FormsModule],
  templateUrl: './login.component.html',
})
export class LoginComponent {
  private readonly auth = inject(AuthService);

  protected username = '';
  protected password = '';
  protected readonly submitting = signal(false);
  protected readonly errorMessage = signal<string | null>(null);

  async onSubmit(): Promise<void> {
    if (this.submitting()) {
      return;
    }

    const user = this.username.trim();
    if (!user || !this.password) {
      this.errorMessage.set('Enter the temporary username and password shown in your terminal.');
      return;
    }

    this.submitting.set(true);
    this.errorMessage.set(null);

    try {
      await this.auth.login(user, this.password);
    } catch (err: unknown) {
      this.errorMessage.set(this.extractError(err));
    } finally {
      this.submitting.set(false);
    }
  }

  private extractError(err: unknown): string {
    if (err instanceof HttpErrorResponse) {
      if (err.status === 429) {
        return err.error?.error ?? 'Too many failed attempts. Wait before trying again.';
      }
      if (err.status === 401) {
        return 'Invalid username or password. Check the latest credentials in your terminal.';
      }
      if (typeof err.error?.error === 'string') {
        return err.error.error;
      }
    }
    return 'Unable to reach Flixofile server.';
  }
}
