import { Component, inject, OnInit } from '@angular/core';
import { AuthService } from './core/auth.service';
import { BrowserComponent } from './features/browser/browser.component';
import { LoginComponent } from './features/login/login.component';

@Component({
  selector: 'app-root',
  imports: [LoginComponent, BrowserComponent],
  templateUrl: './app.html',
  styleUrl: './app.css',
})
export class App implements OnInit {
  protected readonly auth = inject(AuthService);

  ngOnInit(): void {
    void this.auth.checkSession();
  }
}
