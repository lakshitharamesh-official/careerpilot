import { useEffect, useState, type FormEvent } from "react";
import { apiErrorMessage, request } from "../../lib/api";

const feedback: Record<string, string> = {
  connected: "LinkedIn account connected.",
  cancelled: "LinkedIn sign-in was canceled.",
  invalid_flow: "This LinkedIn sign-in expired. Start it again.",
  scope_missing: "LinkedIn hasn’t granted this app the openid, profile, and email permissions. Check the app’s Products and Auth tabs.",
  authorization_failed: "LinkedIn stopped authorization before it returned a sign-in code. Check the developer app’s product access and try again.",
  provider_error: "LinkedIn could not complete sign-in. Try again.",
  email_exists: "Sign in with your existing CareerPilot account, then connect LinkedIn in Settings.",
  email_required: "LinkedIn did not provide a verified email. Create an account with email, then connect LinkedIn in Settings.",
  could_not_connect: "Could not connect this LinkedIn account. It may already be linked to another account.",
};

async function start(path: string) {
  const response = await request(path, { method: "POST" });
  const { url }: { url: string } = await response.json();
  const destination = new URL(url);
  if (destination.origin !== "https://www.linkedin.com") throw new Error("Invalid LinkedIn authorization URL");
  window.location.assign(destination);
}

export function LinkedInSignIn({ result }: { result: string }) {
  const [enabled, setEnabled] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    request("/auth/linkedin/status", { signal: controller.signal })
      .then((r) => r.json())
      .then(({ enabled }) => { if (!controller.signal.aborted) setEnabled(enabled === true); })
      .catch(() => {});
    return () => controller.abort();
  }, []);

  async function connect() {
    setBusy(true);
    setError("");
    try {
      await start("/auth/linkedin/start");
    } catch (error) {
      setError(apiErrorMessage(error));
      setBusy(false);
    }
  }

  return (
    <>
      {(error || feedback[result]) && <p className="mt-3 text-sm text-error" role="alert">{error || feedback[result]}</p>}
      {enabled && <button className="secondary mt-4 w-full" type="button" disabled={busy} onClick={connect}>
        {busy ? "Connecting…" : "Continue with LinkedIn"}
      </button>}
    </>
  );
}

type Status = { connected: boolean; name: string; canDisconnect: boolean };

export function LinkedInSettings({ result }: { result: string }) {
  const [enabled, setEnabled] = useState(false);
  const [status, setStatus] = useState<Status | null>(null);
  const [message, setMessage] = useState(feedback[result] ?? "");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    Promise.all([
      request("/auth/linkedin/status", { signal: controller.signal }).then((r) => r.json()),
      request("/profile/linkedin", { signal: controller.signal }).then((r) => r.json()),
    ]).then(([config, connection]) => {
      if (!controller.signal.aborted) {
        setEnabled(config.enabled === true);
        setStatus(connection);
      }
    }).catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, []);

  async function update(action: "connect" | "disconnect" | "password", password?: string) {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      if (action === "connect") {
        await start("/profile/linkedin/connect");
        return;
      }
      if (action === "disconnect") {
        await request("/profile/linkedin", { method: "DELETE" });
        setStatus((previous) => previous && { ...previous, connected: false, name: "" });
        setMessage("LinkedIn disconnected from CareerPilot.");
      } else {
        await request("/profile/linkedin/password", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ password }),
        });
        setStatus((previous) => previous && { ...previous, canDisconnect: true });
        setMessage("Password saved. You can now disconnect LinkedIn.");
      }
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  function setPassword(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void update("password", String(new FormData(event.currentTarget).get("password")));
  }

  return (
    <section className="card" aria-labelledby="linkedin-heading">
      <h2 id="linkedin-heading" className="font-semibold">LinkedIn</h2>
      {!status && !error && <p className="mt-2 text-sm text-muted" role="status">Checking connection…</p>}
      {status?.connected ? (
        <>
          <p className="mt-2 text-sm text-muted">{status.name ? `Connected as ${status.name}` : "LinkedIn connected"}</p>
          {status.canDisconnect ? (
            <button type="button" className="secondary mt-3" disabled={busy} onClick={() => void update("disconnect")}>Disconnect LinkedIn</button>
          ) : (
            <form className="mt-3" onSubmit={setPassword}>
              <label className="block text-sm">Set a password before disconnecting
                <input className="field" name="password" type="password" autoComplete="new-password" minLength={12} maxLength={256} required />
              </label>
              <button type="submit" className="secondary mt-3" disabled={busy}>Save password</button>
            </form>
          )}
        </>
      ) : status && enabled ? (
        <button type="button" className="secondary mt-3" disabled={busy} onClick={() => void update("connect")}>Connect LinkedIn</button>
      ) : status && <p className="mt-2 text-sm text-muted">LinkedIn sign-in is not configured on this deployment.</p>}
      {message && <p className="mt-3 text-sm text-muted" role="status">{message}</p>}
      {error && <p className="mt-3 text-sm text-error" role="alert">{error}</p>}
    </section>
  );
}
