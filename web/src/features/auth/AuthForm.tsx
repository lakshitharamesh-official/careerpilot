import { useState, type FormEvent } from "react";
import { LinkedInSignIn } from "./LinkedIn";
import { authenticate, authErrorMessage, type AuthMode, type User } from "./api";

export function AuthForm({ onAuthenticated, linkedinResult }: { onAuthenticated: (user: User) => void; linkedinResult: string }) {
  const [mode, setMode] = useState<AuthMode>("login");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const registering = mode === "register";

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    setError("");
    setBusy(true);
    try {
      onAuthenticated(await authenticate(mode, {
        email: String(data.get("email")),
        password: String(data.get("password")),
      }));
    } catch (error) {
      setError(authErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section aria-labelledby="auth-heading" className="w-full max-w-sm">
      <h1 id="auth-heading" className="text-3xl font-semibold tracking-tight">
        {registering ? "Create your account" : "Sign in to CareerPilot"}
      </h1>
      <form onSubmit={submit} className="mt-8 space-y-5">
        <fieldset disabled={busy} className="space-y-5">
          <label className="block text-sm font-medium">
            Email
            <input className="field" name="email" type="email" autoComplete="email" maxLength={254} required />
          </label>
          <label className="block text-sm font-medium">
            Password
            <input
              key={mode}
              className="field"
              name="password"
              type="password"
              autoComplete={registering ? "new-password" : "current-password"}
              minLength={registering ? 12 : undefined}
              required
              aria-describedby={registering ? "password-hint" : undefined}
            />
            {registering && <span className="mt-2 block text-sm font-normal text-muted" id="password-hint">Use at least 12 characters.</span>}
          </label>
          <button className="primary w-full" type="submit">
            {busy ? "Please wait…" : registering ? "Create account" : "Sign in"}
          </button>
        </fieldset>
        {error && <p className="text-sm text-error" role="alert">{error}</p>}
      </form>
      <LinkedInSignIn result={linkedinResult} />
      <p className="mt-6 text-sm text-muted">
        {registering ? "Already have an account?" : "New to CareerPilot?"}{" "}
        <button
          className="text-action"
          type="button"
          disabled={busy}
          onClick={() => {
            setError("");
            setMode(registering ? "login" : "register");
          }}
        >
          {registering ? "Sign in" : "Create an account"}
        </button>
      </p>
    </section>
  );
}
